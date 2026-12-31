package host

import (
	"encoding/binary"
	"errors"
	"time"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// ChooseFilesRequest asks the browser's file chooser for an
// <input type=file> of the tab's page (proto.ChooseFiles): only after
// the user's input in the tab, one at a time. Origin is the browser's
// record of the top-level document's origin (the dialog's title).
type ChooseFilesRequest struct {
	Multiple, Directory bool
	Accept              []string
	Origin              string
	// Done is closed when the tab goes away.
	Done <-chan struct{}
}

// ChosenFile is a file the user chose (engine.ChosenFile).
type ChosenFile struct {
	Name, Type, RelativePath string
	Data                     []byte
	LastModified             time.Time
}

// chooseFiles answers KChooseFiles: the browser's chooser, then the
// files on the call's stream.
func (t *Tab) chooseFiles(m wire.Msg, r wire.Responder) {
	if m.ID == 0 {
		t.fail(errors.New("host: file chooser without a call"))
		return
	}
	q, err := proto.DecodeChooseFiles(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad file chooser request"))
		return
	}
	// Refused before the stream: writing one waits for the tab's credit,
	// and this handler runs on the mux's one worker.
	if t.o.OnChooseFiles == nil || !t.consumeActivation() || !t.choosing.CompareAndSwap(false, true) {
		r.Error("denied")
		return
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		t.choosing.Store(false)
		r.Error("busy")
		return
	}
	req := ChooseFilesRequest{Multiple: q.Multiple, Directory: q.Directory, Accept: q.Accept, Done: t.Done()}
	if top, ok := t.net.Docs.Top(); ok {
		req.Origin = top.Origin
	}
	go func() {
		defer t.choosing.Store(false)
		files := t.o.OnChooseFiles(req)
		if !q.Multiple && !q.Directory && len(files) > 1 {
			files = files[:1]
		}
		sendFiles(s, files)
	}()
}

// sendFiles writes the chooser's answer: within the engine's limits, or
// nothing.
func sendFiles(s wire.StreamWriter, files []ChosenFile) {
	var total int64
	for _, f := range files {
		total += int64(len(f.Data))
	}
	if len(files) > proto.MaxChosenFiles || total > proto.MaxChosenBytes {
		files = nil
	}
	if _, err := s.Write(proto.FilesHead{N: len(files)}.Encode()); err != nil {
		s.Close(err)
		return
	}
	for _, f := range files {
		h := proto.FileHead{Name: f.Name, Type: f.Type, RelativePath: f.RelativePath, Size: int64(len(f.Data))}
		if !f.LastModified.IsZero() {
			h.ModUnixMilli = f.LastModified.UnixMilli()
		}
		hb := h.Encode()
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], uint32(len(hb)))
		if _, err := s.Write(n[:]); err != nil {
			s.Close(err)
			return
		}
		if _, err := s.Write(hb); err != nil {
			s.Close(err)
			return
		}
		for off := 0; off < len(f.Data); off += 64 << 10 {
			if _, err := s.Write(f.Data[off:min(off+64<<10, len(f.Data))]); err != nil {
				s.Close(err)
				return
			}
		}
	}
	s.Close(nil)
}
