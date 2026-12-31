package tab

import (
	"browser/netload"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

type downloadTransfer struct {
	resp  *netload.Response
	st    *netload.Stream
	abort func()
}

func (d *downloadTransfer) close() {
	if d.st != nil {
		d.st.Close()
	}
	if d.abort != nil {
		d.abort()
	}
}
func (t *tab) keepDownload(resp *netload.Response, st *netload.Stream, abort func()) (uint64, error) {
	d := &downloadTransfer{resp, st, abort}
	t.downloadsMu.Lock()
	if len(t.downloads) >= 4 {
		t.downloadsMu.Unlock()
		d.close()
		return 0, errors.New("too many pending downloads")
	}
	if t.downloads == nil {
		t.downloads = map[uint64]*downloadTransfer{}
	}
	id := uploadIDs.Add(1)
	t.downloads[id] = d
	t.downloadsMu.Unlock()
	go func() {
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-t.stop:
		}
		t.downloadsMu.Lock()
		d := t.downloads[id]
		delete(t.downloads, id)
		t.downloadsMu.Unlock()
		if d != nil {
			d.close()
		}
	}()
	return id, nil
}
func (t *tab) downloadBody(m wire.Msg, r wire.Responder) {
	if len(m.Payload) != 8 {
		r.Error("invalid download ID")
		return
	}
	id := binary.LittleEndian.Uint64(m.Payload)
	t.downloadsMu.Lock()
	d := t.downloads[id]
	delete(t.downloads, id)
	t.downloadsMu.Unlock()
	if d == nil {
		r.Error("expired download")
		return
	}
	s := r.Stream()
	go func() {
		defer d.close()
		head := *d.resp
		head.Body = nil
		h := proto.EncodeHead(&head, false)
		if h == nil {
			s.Close(proto.ErrBad)
			return
		}
		if _, err := s.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(h)))); err != nil {
			return
		}
		if _, err := s.Write(h); err != nil {
			return
		}
		var total int64
		write := func(b []byte) error {
			total += int64(len(b))
			if total > 1<<44 {
				return netload.ErrTooLarge
			}
			_, err := s.Write(b)
			return err
		}
		if err := write(d.resp.Body); err != nil {
			s.Close(err)
			return
		}
		if d.st != nil {
			if !d.st.ContinueAsDownload(1 << 44) {
				s.Close(errors.New("download expired"))
				return
			}
			for {
				b, err := d.st.Next()
				if len(b) > 0 {
					if e := write(b); e != nil {
						s.Close(e)
						return
					}
				}
				if err != nil {
					if err == io.EOF {
						err = nil
					}
					s.Close(err)
					return
				}
			}
		}
		s.Close(nil)
	}()
}
