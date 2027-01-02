package host

import (
	"errors"
	"time"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// Request bodies over proto.InlineBody come ahead in pieces (KUpload),
// kept here until the request that names them; within the broker's
// body limit, a few at a time, for a short while.
const (
	maxUploadBody    = 8 << 20  // one body (broker.Build's limit)
	maxUploadPending = 16 << 20 // all of a tab's bodies, unclaimed or in a fetch still running
	maxUploads       = 8        // unclaimed bodies of a tab
	uploadTTL        = 2 * time.Minute
)

type upload struct {
	data []byte
	done bool
	at   time.Time
}

type uploads struct {
	m map[uint64]*upload
	// bytes: unclaimed bodies and those of fetches still running (a
	// claimed body stays counted until releaseUpload)
	bytes int
}

// expireLocked drops old unclaimed bodies; t.upMu is held.
func (t *Tab) expireUploadsLocked() {
	for id, u := range t.up.m {
		if time.Since(u.at) > uploadTTL {
			t.up.bytes -= len(u.data)
			delete(t.up.m, id)
		}
	}
}

// upload answers KUpload: a piece is added, or refused (and that body
// dropped) past a limit.
func (t *Tab) upload(m wire.Msg, r wire.Responder) {
	if m.ID == 0 {
		t.fail(errors.New("host: upload without a call"))
		return
	}
	p, err := proto.DecodeUpload(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad upload"))
		return
	}
	t.upMu.Lock()
	defer t.upMu.Unlock()
	t.expireUploadsLocked()
	if t.up.m == nil {
		t.up.m = map[uint64]*upload{}
	}
	u := t.up.m[p.ID]
	if u == nil {
		if len(t.up.m) >= maxUploads {
			r.Error("too many uploads")
			return
		}
		u = &upload{at: time.Now()}
		t.up.m[p.ID] = u
	}
	if u.done || len(u.data)+len(p.Data) > maxUploadBody || t.up.bytes+len(p.Data) > maxUploadPending {
		t.up.bytes -= len(u.data)
		delete(t.up.m, p.ID)
		r.Error("upload refused")
		return
	}
	u.data = append(u.data, p.Data...)
	t.up.bytes += len(p.Data)
	u.done = p.Last
	r.Reply(proto.KUpload, nil)
}

// takeUpload returns and forgets a complete body sent ahead; its bytes
// stay counted until releaseUpload(len(body)), when its fetch ends.
func (t *Tab) takeUpload(id uint64) ([]byte, bool) {
	t.upMu.Lock()
	defer t.upMu.Unlock()
	t.expireUploadsLocked()
	u := t.up.m[id]
	if u == nil || !u.done {
		return nil, false
	}
	delete(t.up.m, id)
	return u.data, true
}

// releaseUpload uncounts a claimed body whose fetch ended.
func (t *Tab) releaseUpload(n int) {
	t.upMu.Lock()
	t.up.bytes -= n
	t.upMu.Unlock()
}
