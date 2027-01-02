package tab

import (
	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func (t *tab) miscMessage(m wire.Msg, r wire.Responder) {
	q, e := proto.DecodeMisc(m.Payload)
	p := t.currentPage()
	t.mu.Lock()
	doc := t.top
	t.mu.Unlock()
	if e != nil || p == nil || q.Doc != doc {
		r.Error("stale document")
		return
	}
	reply := func(v proto.Misc) { v.Doc = q.Doc; r.Reply(proto.KMisc, proto.EncodeMisc(v)) }
	batch := func(b engine.TranslateBatch) { reply(proto.Misc{Batch: b}) }
	switch q.Op {
	case "selection":
		n := q.N
		if n <= 0 {
			n = proto.MaxSelectedText
		}
		p.SelectedTextForDocument(q.Doc, min(n, proto.MaxSelectedText), func(s string) { reply(proto.Misc{Text: s}) })
	case "wheel":
		p.SendZoomWheel(q.Wheel, func(b bool) { reply(proto.Misc{Flag: b}) })
	case "inspect":
		p.ContextInspectForDocument(q.Doc, q.ID, func(s string) { reply(proto.Misc{Text: s}) })
	case "info":
		p.TranslateInfo(func(i engine.TranslatePageInfo) { reply(proto.Misc{Info: i}) })
	case "next":
		p.TranslateNext(q.Generation, min(max(q.N, 1), 200), min(max(q.Chars, 100), 64<<10), batch)
	case "apply":
		p.TranslateApply(q.Generation, q.Translations, q.Failed, batch)
	case "watch":
		var notify func()
		if q.Flag {
			notify = func() { t.mux.Notify(proto.KTranslateChanged, proto.EncodeMisc(proto.Misc{Op: "changed", Doc: q.Doc})) }
		}
		p.TranslateWatch(q.Generation, notify)
		reply(proto.Misc{})
	case "show":
		p.TranslateShow(q.Generation, q.Flag)
		reply(proto.Misc{})
	case "stop":
		p.TranslateStop(q.Generation)
		reply(proto.Misc{})
	case "retry":
		p.TranslateRetry(q.Generation)
		reply(proto.Misc{})
	default:
		r.Error("invalid operation")
	}
}
