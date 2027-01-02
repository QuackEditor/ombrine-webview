package host

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"browser/engine"
	"browser/tabproc/proto"
)

var domSessions atomic.Uint64

func (t *Tab) DOMSession() uint64 { return t.domSession }

func (t *Tab) InspectDOM(ctx context.Context, q engine.DOMQuery) (engine.DOMResult, bool) {
	var v engine.DOMResult
	q.Client = t.MiscDoc()
	if q.Client == 0 {
		return v, false
	}
	b, err := json.Marshal(q)
	if err != nil || len(b) > 16<<10 {
		return v, false
	}
	m, err := t.mux.Call(ctx, proto.KInspectDOM, b)
	if err != nil || t.MiscDoc() != q.Client || m.Kind != proto.KInspectDOM || json.Unmarshal(m.Payload, &v) != nil {
		return engine.DOMResult{}, false
	}
	return v, true
}

func (t *Tab) MarkDOM(mark engine.DOMMark) {
	mark.Client = t.MiscDoc()
	if mark.Client == 0 {
		return
	}
	b, _ := json.Marshal(mark)
	t.mux.Notify(proto.KMarkDOM, b)
}
