package tab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"time"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func (t *tab) printMessage(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodePrintReq(m.Payload)
	p := t.currentPage()
	if err != nil || p == nil {
		if m.ID != 0 {
			r.Error("invalid print request")
		}
		return
	}
	switch q.Op {
	case "begin":
		if m.ID == 0 {
			p.BeginPrint()
		}
	case "end":
		if m.ID == 0 {
			p.EndPrint()
		}
	case "pdf", "preview", "save":
		if m.ID == 0 {
			return
		}
		go t.runPrint(p, q, r)
	}
}

func (t *tab) runPrint(p *engine.Page, q proto.PrintReq, r wire.Responder) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	go func() {
		select {
		case <-r.Canceled():
			cancel()
		case <-ctx.Done():
		}
	}()
	s := r.Stream()
	switch q.Op {
	case "pdf":
		pdf, info, err := p.PrintToPDF(ctx, q.Settings)
		if err != nil || len(pdf) > proto.MaxPrintPDF {
			s.Close(errPrint(err))
			return
		}
		writePrintStream(s, info, pdf)
	case "preview":
		scale := q.Scale
		if scale == 0 {
			scale = 0.25
		}
		pages, info, err := p.PrintPreview(ctx, q.Settings, scale, q.MaxPages)
		if err != nil || len(pages) > proto.MaxPrintPreview {
			s.Close(errPrint(err))
			return
		}
		writePreviewStream(s, info, pages)
	case "save":
		if q.Save.MaxBytes == 0 {
			q.Save.MaxBytes = proto.MaxPrintSave
		}
		saved, err := p.SavePage(ctx, q.Save)
		if err != nil || saved == nil {
			s.Close(errPrint(err))
			return
		}
		writeSaveStream(s, saved)
	}
}

func errPrint(err error) error {
	if err != nil {
		return err
	}
	return errString("print refused")
}

type errString string

func (e errString) Error() string { return string(e) }

func writePrintStream(s wire.StreamWriter, info engine.PrintInfo, pdf []byte) {
	meta, err := json.Marshal(info)
	head := proto.EncodePrintHead(meta)
	if err != nil || head == nil {
		s.Close(errString("print info"))
		return
	}
	if _, err := s.Write(head); err != nil {
		s.Close(err)
		return
	}
	writeChunks(s, pdf)
}

func writePreviewStream(s wire.StreamWriter, info engine.PrintInfo, pages []*image.RGBA) {
	meta, err := json.Marshal(info)
	head := proto.EncodePrintHead(meta)
	if err != nil || head == nil {
		s.Close(errString("print info"))
		return
	}
	var n [4]byte
	binary.LittleEndian.PutUint32(n[:], uint32(len(pages)))
	if _, err := s.Write(append(head, n[:]...)); err != nil {
		s.Close(err)
		return
	}
	for _, img := range pages {
		if img == nil || img.Rect.Empty() || int64(img.Rect.Dx())*int64(img.Rect.Dy()) > proto.MaxPrintPixels {
			s.Close(errString("preview page"))
			return
		}
		var dim [8]byte
		binary.LittleEndian.PutUint32(dim[0:], uint32(img.Rect.Dx()))
		binary.LittleEndian.PutUint32(dim[4:], uint32(img.Rect.Dy()))
		if _, err := s.Write(dim[:]); err != nil {
			s.Close(err)
			return
		}
		row := img.Rect.Dx() * 4
		for y := 0; y < img.Rect.Dy(); y++ {
			o := y * img.Stride
			if _, err := s.Write(img.Pix[o : o+row]); err != nil {
				s.Close(err)
				return
			}
		}
	}
	s.Close(nil)
}

func writeSaveStream(s wire.StreamWriter, saved *engine.SavedPage) {
	total := len(saved.Data)
	type fileMeta struct {
		Name string
		Size int
	}
	meta := struct {
		Title, URL     string
		Saved, Skipped int
		DataSize       int
		Files          []fileMeta
	}{Title: clipPrint(saved.Title, 1024), URL: clipPrint(saved.URL, 4096), Saved: saved.Saved, Skipped: saved.Skipped, DataSize: len(saved.Data)}
	for _, f := range saved.Files {
		if len(meta.Files) >= 1500 || len(f.Name) == 0 || len(f.Name) > 255 {
			s.Close(errString("save file"))
			return
		}
		total += len(f.Data)
		meta.Files = append(meta.Files, fileMeta{Name: f.Name, Size: len(f.Data)})
	}
	if total > proto.MaxPrintSave {
		s.Close(errString("save too large"))
		return
	}
	raw, err := json.Marshal(meta)
	head := proto.EncodePrintHead(raw)
	if err != nil || head == nil {
		s.Close(errString("save info"))
		return
	}
	if _, err := s.Write(head); err != nil {
		s.Close(err)
		return
	}
	if err := writeChunksErr(s, saved.Data); err != nil {
		s.Close(err)
		return
	}
	for _, f := range saved.Files {
		if err := writeChunksErr(s, f.Data); err != nil {
			s.Close(err)
			return
		}
	}
	s.Close(nil)
}

func writeChunks(s wire.StreamWriter, b []byte) {
	if err := writeChunksErr(s, b); err != nil {
		s.Close(err)
		return
	}
	s.Close(nil)
}

func writeChunksErr(s wire.StreamWriter, b []byte) error {
	for len(b) > 0 {
		n := min(len(b), 64<<10)
		if _, err := s.Write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func clipPrint(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
