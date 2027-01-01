package host

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"io"
	"path"
	"path/filepath"
	"strings"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

var errPrint = errors.New("host: print failed")

// printErr maps a stream error back to its sentinel: only the message
// crosses the wire, so the engine's two print sentinels are recognized by
// text. The UI closes the preview when the page navigated mid-print
// (ErrPrintDocumentChanged) and asks to check a preview that changed
// (ErrPrintPreviewStale); any other error is shown as a print failure.
func printErr(err error) error {
	for _, sentinel := range []error{engine.ErrPrintDocumentChanged, engine.ErrPrintPreviewStale} {
		if err != nil && err.Error() == sentinel.Error() {
			return sentinel
		}
	}
	return err
}

func (t *Tab) printRequest(m wire.Msg) {
	if m.ID != 0 || len(m.Payload) != 0 {
		t.fail(errors.New("host: bad print request"))
		return
	}
	if t.o.OnPrint != nil {
		t.o.OnPrint()
	}
}

func (t *Tab) BeginPrint() {
	b := (proto.PrintReq{Op: "begin"}).Encode()
	if b != nil {
		t.mux.Notify(proto.KPrint, b)
	}
}

func (t *Tab) EndPrint() {
	b := (proto.PrintReq{Op: "end"}).Encode()
	if b != nil {
		t.mux.Notify(proto.KPrint, b)
	}
}

func (t *Tab) PrintToPDF(ctx context.Context, s engine.PrintSettings) ([]byte, engine.PrintInfo, error) {
	body, err := t.printStream(ctx, proto.PrintReq{Op: "pdf", Settings: s})
	if err != nil {
		return nil, engine.PrintInfo{}, err
	}
	defer body.Close()
	var info engine.PrintInfo
	if err := readPrintHead(body, &info); err != nil {
		return nil, info, printErr(err)
	}
	pdf, err := io.ReadAll(io.LimitReader(body, proto.MaxPrintPDF+1))
	if err != nil {
		return nil, info, printErr(err)
	}
	if len(pdf) > proto.MaxPrintPDF {
		return nil, info, errPrint
	}
	return pdf, info, nil
}

func (t *Tab) PrintPreview(ctx context.Context, s engine.PrintSettings, scale float64, maxPages int) ([]*image.RGBA, engine.PrintInfo, error) {
	body, err := t.printStream(ctx, proto.PrintReq{Op: "preview", Settings: s, Scale: scale, MaxPages: maxPages})
	if err != nil {
		return nil, engine.PrintInfo{}, err
	}
	defer body.Close()
	var info engine.PrintInfo
	if err := readPrintHead(body, &info); err != nil {
		return nil, info, printErr(err)
	}
	var nbuf [4]byte
	if _, err := io.ReadFull(body, nbuf[:]); err != nil {
		return nil, info, printErr(err)
	}
	n := int(binary.LittleEndian.Uint32(nbuf[:]))
	if n < 0 || n > proto.MaxPrintPreview || maxPages > 0 && n > maxPages {
		return nil, info, errPrint
	}
	remaining := proto.MaxPreviewBytes / 4
	pages := make([]*image.RGBA, 0, n)
	for i := 0; i < n; i++ {
		var dim [8]byte
		if _, err := io.ReadFull(body, dim[:]); err != nil {
			return nil, info, printErr(err)
		}
		w, h := int(binary.LittleEndian.Uint32(dim[0:])), int(binary.LittleEndian.Uint32(dim[4:]))
		if w <= 0 || h <= 0 || w > min(remaining, proto.MaxPrintPixels)/h {
			return nil, info, errPrint
		}
		remaining -= w * h
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if _, err := io.ReadFull(body, img.Pix); err != nil {
			return nil, info, printErr(err)
		}
		pages = append(pages, img)
	}
	return pages, info, nil
}

func (t *Tab) SavePage(ctx context.Context, opts engine.SaveOptions) (*engine.SavedPage, error) {
	// The caller's limit stands when it is below the protocol's.
	maxBytes := int64(proto.MaxPrintSave)
	if opts.MaxBytes > 0 && int64(opts.MaxBytes) < maxBytes {
		maxBytes = int64(opts.MaxBytes)
	} else {
		opts.MaxBytes = proto.MaxPrintSave
	}
	body, err := t.printStream(ctx, proto.PrintReq{Op: "save", Save: opts})
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var meta struct {
		Title, URL     string
		Saved, Skipped int
		// Sizes are decoded as 64-bit and checked before any use as int,
		// so a total cannot wrap on a 32-bit build.
		DataSize int64
		Files    []struct {
			Name string
			Size int64
		}
	}
	if err := readPrintHead(body, &meta); err != nil {
		return nil, printErr(err)
	}
	if len(meta.Files) > 1500 || len(meta.Title) > 1024 || len(meta.URL) > 4096 || meta.DataSize < 0 || meta.DataSize > maxBytes {
		return nil, errPrint
	}
	total := meta.DataSize
	for _, f := range meta.Files {
		if f.Size < 0 || f.Size > maxBytes || !plainFileName(f.Name) {
			return nil, errPrint
		}
		if total += f.Size; total < 0 || total > maxBytes {
			return nil, errPrint
		}
	}
	data := make([]byte, meta.DataSize)
	if _, err := io.ReadFull(body, data); err != nil {
		return nil, err
	}
	out := &engine.SavedPage{Title: meta.Title, URL: meta.URL, Data: data, Saved: meta.Saved, Skipped: meta.Skipped}
	for _, f := range meta.Files {
		buf := make([]byte, f.Size)
		if _, err := io.ReadFull(body, buf); err != nil {
			return nil, err
		}
		out.Files = append(out.Files, engine.SavedFile{Name: f.Name, Data: buf})
	}
	return out, nil
}

// plainFileName reports whether name, which comes from the tab, can only
// name a file directly inside the companion folder: no path separator of
// either platform, no drive or alternate stream colon, and no leading
// dot (so not "." or ".." either). Names the browser receives are used
// for more than writing (the mark of the web is set on each saved file),
// so the check belongs here, not only in the writer.
func plainFileName(name string) bool {
	if name == "" || len(name) > 255 || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") {
		return false
	}
	return name == filepath.Base(name) && name == path.Base(name)
}

func (t *Tab) printStream(ctx context.Context, q proto.PrintReq) (io.ReadCloser, error) {
	b := q.Encode()
	if b == nil {
		return nil, errPrint
	}
	_, body, err := t.mux.CallStream(ctx, proto.KPrint, b)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errPrint
	}
	return body, nil
}

func readPrintHead(r io.Reader, v any) error {
	var nbuf [4]byte
	if _, err := io.ReadFull(r, nbuf[:]); err != nil {
		return err
	}
	n := int(binary.LittleEndian.Uint32(nbuf[:]))
	if n <= 0 || n > proto.MaxPrintJSON {
		return errPrint
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
