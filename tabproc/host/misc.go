package host

import (
	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// MiscCall never runs on the host mux worker. Only browser UI actions can
// request text; replies are discarded if the browser's document changed.
func (t *Tab) MiscCall(q proto.Misc) proto.Misc {
	t.miscBusy.Lock()
	defer t.miscBusy.Unlock()
	d, ok := t.net.Docs.Top()
	if !ok {
		return proto.Misc{}
	}
	if q.Doc != 0 && q.Doc != uint64(d.ID) {
		return proto.Misc{Batch: failedMisc()}
	}
	q.Doc = uint64(d.ID)
	if q.Generation != 0 {
		if q.Generation != q.Doc || t.miscGen == 0 {
			return proto.Misc{Batch: failedMisc()}
		}
		q.Generation = t.miscGen
	}
	b := proto.EncodeMisc(q)
	if b == nil {
		return proto.Misc{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, e := t.mux.Call(ctx, proto.KMisc, b)
	v, err := proto.DecodeMisc(m.Payload)
	now, live := t.net.Docs.Top()
	if e != nil || err != nil || !live || now.ID != d.ID || v.Doc != q.Doc {
		return proto.Misc{Batch: failedMisc()}
	}
	if q.Op == "info" {
		if v.Info.Client != q.Doc {
			return proto.Misc{Info: engine.TranslatePageInfo{Doc: q.Doc, URL: d.URL.String()}}
		}
		t.miscGen = v.Info.Doc
		v.Info.Doc = uint64(d.ID)
	}
	if q.Op == "selection" {
		n := q.N
		if n <= 0 || n > proto.MaxSelectedText {
			n = proto.MaxSelectedText
		}
		if len(v.Text) > n {
			for n > 0 && v.Text[n]&0xc0 == 0x80 {
				n--
			}
			v.Text = v.Text[:n]
		}
	}
	if q.Op == "inspect" {
		if len(v.Text) < 2 || len(v.Text) > 24 || v.Text[0] != 'e' {
			v.Text = ""
		} else {
			for _, c := range v.Text[1:] {
				if c < '0' || c > '9' {
					v.Text = ""
					break
				}
			}
		}
	}
	v.Batch.Doc = uint64(d.ID)
	if d.URL == nil {
		return proto.Misc{Batch: failedMisc()}
	}
	v.Info.URL = d.URL.String()
	v.Info.Allowed = v.Info.Allowed && !d.Sandbox && (d.URL.Scheme == "http" || d.URL.Scheme == "https")
	return v
}

func failedMisc() engine.TranslateBatch { return engine.TranslateBatch{Err: "the page changed"} }

func (t *Tab) MiscDoc() uint64 {
	d, ok := t.net.Docs.Top()
	if !ok {
		return 0
	}
	return uint64(d.ID)
}

type translationWatch struct {
	mu   sync.Mutex
	doc  uint64
	fn   func()
	last time.Time
	busy atomic.Bool
}

func (t *Tab) SetTranslationWatch(doc uint64, fn func()) {
	w := &t.translation
	w.mu.Lock()
	w.doc = doc
	w.last = time.Time{}
	w.fn = fn
	w.mu.Unlock()
}

// A notification can only wake an existing browser-requested translation. It
// carries no text, authority or provider options and runs no slow mux work.
func (t *Tab) translationChanged(m wire.Msg) {
	if len(m.Payload) > 512 {
		return
	}
	q, e := proto.DecodeMisc(m.Payload)
	if e != nil || q.Op != "changed" || t.MiscDoc() != q.Doc {
		return
	}
	w := &t.translation
	w.mu.Lock()
	fn := w.fn
	if w.doc != q.Doc || fn == nil || time.Since(w.last) < time.Second || !w.busy.CompareAndSwap(false, true) {
		w.mu.Unlock()
		return
	}
	w.last = time.Now()
	w.mu.Unlock()
	go func() {
		defer w.busy.Store(false)
		if t.MiscDoc() == q.Doc {
			fn()
		}
	}()
}
