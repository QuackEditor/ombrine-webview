package tab

import (
	"browser/a11y"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func (t *tab) accessibilityText(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeAXText(m.Payload)
	if err != nil || m.ID == 0 {
		r.Error("invalid accessibility text query")
		return
	}
	t.mu.Lock()
	p := t.page
	session, epoch := t.axSession, uint64(0)
	if t.axMirror != nil {
		epoch = t.axMirror.Doc().Epoch
	}
	t.mu.Unlock()
	if p == nil || q.Session != session || q.Epoch != epoch || epoch == 0 {
		r.Error("stale accessibility text query")
		return
	}
	var res proto.AXTextResult
	if q.Op == "rects" {
		res.Rects = p.CharRects(q.Node, q.Start, q.End)
		res.Offset = -1
	} else {
		res.Offset = p.OffsetAt(q.Node, q.X, q.Y)
	}
	b := res.Encode()
	if b == nil {
		r.Error("accessibility text result refused")
		return
	}
	r.Reply(proto.KAccessibilityText, b)
}

// IPC worker owns axMirror and axSession; the observer captures immutable
// subscription data and runs only on the engine loop.
func (t *tab) accessibility(m wire.Msg, r wire.Responder) {
	if m.Kind == proto.KAccessibilityText {
		t.accessibilityText(m, r)
		return
	}
	a, err := proto.DecodeAX(m.Payload)
	if err != nil {
		return
	}
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p == nil {
		return
	}
	if m.Kind == proto.KAccessibilityAction {
		if a.Action != nil && a.Update == nil && a.Session == t.axSession && t.axMirror != nil && a.Epoch == t.axMirror.Doc().Epoch {
			act := *a.Action
			act.Epoch = a.Epoch // checked here; the engine checks it again on its loop
			t.axMirror.Do(act)
		}
		return
	}
	if a.Update != nil || a.Action != nil {
		return
	}
	t.axSession = a.Session
	t.axMirror = nil
	if !a.Enabled {
		p.SetAccessibility(nil)
		return
	}
	mirror := a11y.NewHub().NewTree()
	session := a.Session
	mirror.SetUpdateObserver(func(u *a11y.Update) {
		b := (proto.AX{Session: session, Epoch: mirror.Doc().Epoch, Update: u}).Encode()
		if b != nil {
			if t.mux.Notify(proto.KAccessibility, b) != nil {
				t.mux.Close()
			}
		} else {
			// Never silently lose a delta. End the connection rather than publish
			// a permanently inconsistent tree on the browser side.
			t.mux.Close()
		}
	})
	t.axMirror = mirror
	p.SetAccessibility(mirror)
}
