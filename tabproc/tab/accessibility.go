package tab

import (
	"browser/a11y"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// IPC worker owns axMirror and axSession; the observer captures immutable
// subscription data and runs only on the engine loop.
func (t *tab) accessibility(m wire.Msg) {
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
