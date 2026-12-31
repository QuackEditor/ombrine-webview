package tab

import (
	"encoding/json"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func (t *tab) inspectDOM(m wire.Msg, r wire.Responder) {
	p := t.currentPage()
	if m.Kind == proto.KMarkDOM {
		var mark engine.DOMMark
		if p != nil && m.ID == 0 && len(m.Payload) <= 256 && json.Unmarshal(m.Payload, &mark) == nil && mark.Client != 0 {
			p.MarkDOM(mark)
		}
		return
	}
	var q engine.DOMQuery
	if p == nil || m.ID == 0 || len(m.Payload) > 16<<10 || json.Unmarshal(m.Payload, &q) != nil || q.Client == 0 {
		r.Error("invalid DOM query")
		return
	}
	p.InspectDOMQuery(q, func(v engine.DOMResult) {
		go func() {
			// Stay within one wire message even for a very large style or data URL.
			// Preserve the path, children and box when reducing the detail.
			for {
				b, err := json.Marshal(v)
				if err != nil {
					r.Error("invalid DOM result")
					return
				}
				if len(b) <= wire.MaxMsg-12 {
					r.Reply(proto.KInspectDOM, b)
					return
				}
				if n := len(v.Attrs); n > 0 {
					v.MoreAttrs += n - n/2
					v.Attrs = v.Attrs[:n/2]
				} else if n := len(v.Style); n > 0 {
					v.Style = v.Style[:n/2]
				} else {
					r.Error("DOM result too large")
					return
				}
			}
		}()
	})
}
