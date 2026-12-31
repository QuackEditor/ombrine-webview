package tab

import (
	"context"
	"encoding/binary"
	"io"
	"time"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// chooseFiles is the engine's OnChooseFiles: the browser shows its
// chooser and streams the files back (proto.ChooseFiles).
func (t *tab) chooseFiles(r engine.FileChooserRequest) {
	go func() {
		r.Reply(t.readChosen(r))
	}()
}

func (t *tab) readChosen(r engine.FileChooserRequest) []engine.ChosenFile {
	return t.readFiles(proto.KChooseFiles, proto.ChooseFiles{Multiple: r.Multiple, Directory: r.Directory, Accept: r.Accept}.Encode())
}
func (t *tab) readFiles(kind wire.Kind, payload []byte) []engine.ChosenFile {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour) // the user may take a while
	defer cancel()
	_, s, err := t.mux.CallStream(ctx, kind, payload)
	if err != nil || s == nil {
		return nil
	}
	defer s.Close()
	var h [4]byte
	if _, err := io.ReadFull(s, h[:]); err != nil {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(h[:]))
	if n < 0 || n > proto.MaxChosenFiles {
		return nil
	}
	var files []engine.ChosenFile
	var total int64
	for range n {
		if _, err := io.ReadFull(s, h[:]); err != nil {
			return nil
		}
		hl := binary.LittleEndian.Uint32(h[:])
		if hl > proto.FileHeadLen {
			return nil
		}
		hb := make([]byte, hl)
		if _, err := io.ReadFull(s, hb); err != nil {
			return nil
		}
		fh, err := proto.DecodeFileHead(hb)
		if err != nil || total+fh.Size > proto.MaxChosenBytes {
			return nil
		}
		total += fh.Size
		data := make([]byte, fh.Size)
		if _, err := io.ReadFull(s, data); err != nil {
			return nil
		}
		f := engine.ChosenFile{Name: fh.Name, Type: fh.Type, RelativePath: fh.RelativePath, Data: data}
		if fh.ModUnixMilli != 0 {
			f.LastModified = time.UnixMilli(fh.ModUnixMilli)
		}
		files = append(files, f)
	}
	return files
}
