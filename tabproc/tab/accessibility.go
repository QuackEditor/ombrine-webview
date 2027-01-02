package tab

import (
	"unicode/utf8"

	"browser/a11y"
	"browser/engine"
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
		b := (proto.AX{Session: session, Epoch: mirror.Doc().Epoch, Update: clipAXUpdate(u)}).Encode()
		if b != nil {
			if t.mux.Notify(proto.KAccessibility, b) != nil {
				t.mux.Close()
			}
			return
		}
		// An update the transport cannot carry (a tree of more than its
		// node budget in one publication): never publish a partial delta,
		// and never end the page for it. The tab's accessibility ends
		// instead: the browser drops the subscription's tree.
		t.endAccessibility(p, session)
	})
	t.axMirror = mirror
	p.SetAccessibility(mirror)
}

// endAccessibility ends the page's accessibility publication after
// session: the browser is told, and the engine stops maintaining the tree.
func (t *tab) endAccessibility(p *engine.Page, session uint64) {
	t.mu.Lock()
	current := t.axSession == session
	t.mu.Unlock()
	if !current {
		return
	}
	t.mux.Notify(proto.KAccessibility, (proto.AX{Session: session, Enabled: false}).Encode())
	p.SetAccessibility(nil) // goroutine-safe: it posts to the page loop
}

// axString is the transport's bound on one accessibility string.
const axString = proto.MaxAXString

// clipAXUpdate returns u with its strings cut to the transport's bound at
// a rune boundary (a long aria-label or text value must not make the
// update unpublishable); the nodes are copied, the tree's own are not
// touched.
func clipAXUpdate(u *a11y.Update) *a11y.Update {
	out := *u
	out.Nodes = make([]a11y.Node, len(u.Nodes))
	for i := range u.Nodes {
		n := &u.Nodes[i]
		out.Nodes[i] = *n
		c := &out.Nodes[i]
		c.Name, c.Description, c.Value = clipAXString(n.Name), clipAXString(n.Description), clipAXString(n.Value)
		c.Placeholder, c.KeyShortcuts, c.Lang, c.URL = clipAXString(n.Placeholder), clipAXString(n.KeyShortcuts), clipAXString(n.Lang), clipAXString(n.URL)
	}
	out.Title = clipAXString(u.Title)
	return &out
}

// clipAXString cuts s to at most axString bytes, at a rune boundary.
func clipAXString(s string) string {
	if len(s) <= axString {
		return s
	}
	s = s[:axString]
	for len(s) > 0 && !utf8.RuneStart(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}
