package engine

import (
	"context"
	"strings"
	"testing"

	"browser/dom"
	"browser/platform"
)

type testRemoteDOM struct {
	*fakeInspect
	target  *Page
	session uint64
}

func (r *testRemoteDOM) InspectTab(id string) InspectTarget {
	if id == "t" {
		return r
	}
	return nil
}
func (r *testRemoteDOM) RemoteDOM() DOMInspector { return r }
func (r *testRemoteDOM) URL() string             { return "https://example.test/" }
func (r *testRemoteDOM) DOMSession() uint64      { return r.session }
func (r *testRemoteDOM) MarkDOM(m DOMMark)       { r.target.MarkDOM(m) }
func (r *testRemoteDOM) InspectDOM(ctx context.Context, q DOMQuery) (DOMResult, bool) {
	ch := make(chan DOMResult, 1)
	r.target.InspectDOMQuery(q, func(v DOMResult) { ch <- v })
	select {
	case v := <-ch:
		return v, true
	case <-ctx.Done():
		return DOMResult{}, false
	}
}

func TestInspectRemoteDOM(t *testing.T) {
	t.Parallel()
	target := loadPage(t, `<main id="first" style="width:72px;height:20px"><span id="second" title="&lt;img&gt;">two</span></main>`)
	r := &testRemoteDOM{&fakeInspect{}, target.Page, 42}
	tp := newTestPage(t, false, func(c *Config) { c.Inspect = r })
	tp.load("about:inspect?tab=t&view=element")
	waitText(t, tp, "sandbox tree", "main#first")
	ref := domPrefix(r) + childRef(t, target, "first")
	x0, y0, x1, y1 := nodeBox(tp, named("button", "el", ref), true)
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseMove, X: int((x0 + x1) / 2), Y: int((y0 + y1) / 2)})
	target.waitFor("sandbox highlight", func(d *Doc) bool { return d.ds.inspectMarkRect().W() == 72 })
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseLeave})
	target.waitFor("sandbox clear", func(d *Doc) bool { return d.ds.inspectMark == nil })
	ipAct(tp, formWith("op", "sel"), nil, "el="+ref)
	waitText(t, tp, "sandbox details", "72 × 20")
	if strings.Contains(docText(tp), "Inline CSS") || hasElement(tp, named("textarea", "css", "")) {
		t.Fatal("remote style editor")
	}
	ipAct(tp, formWith("op", "find"), map[string]string{"sel": "#second"}, "")
	waitText(t, tp, "selector result", "<img>")
	if hasElement(tp, func(n *dom.Node) bool { return n.IsHTMLElement("img") }) {
		t.Fatal("attribute became markup")
	}
	tp.SelectInspectedElement("t", nil, 0, ref)
	waitText(t, tp, "context selection", "72 × 20")
	replacement := &testRemoteDOM{&fakeInspect{}, target.Page, 43}
	if s := remoteSnapshot(t.Context(), replacement, ref, false, "", 0, nil); s.ElErr == "" || s.El != nil {
		t.Fatal("stale process ref resolved")
	}
	target.load("data:text/html,<title>Replacement</title><main id=first></main>")
	tp.do(func(d *Doc) { d.ds.inspectSnapshot(true) })
	waitText(t, tp, "stale node", "no longer in the page")
	ipAct(tp, formWith("op", "dom"), nil, "")
	waitText(t, tp, "new tree", "main#first")
}

func TestInspectDOMPaginationMutation(t *testing.T) {
	t.Parallel()
	target := loadPage(t, "<main>"+strings.Repeat("<i></i>", 2*inspectDOMRows)+"</main>")
	r := &testRemoteDOM{&fakeInspect{}, target.Page, 17}
	page := func(anchor string, commit uint64) inspectSnap {
		t.Helper()
		s := remoteSnapshot(t.Context(), r, "", false, domLocalRef(r, anchor), commit, nil)
		if !s.Answered || s.DOM == nil || len(s.DOM.Rows) == 0 {
			t.Fatal("empty DOM page")
		}
		return s
	}
	first := page("", 0)
	if first.DOM.NextRef == "" {
		t.Fatal("missing next page")
	}
	target.Eval(`document.body.insertBefore(document.createElement('hr'),document.body.firstChild)`)
	second := page(first.DOM.NextRef, first.commit)
	if second.DOM.Rows[0].Ref != first.DOM.NextRef || second.DOM.Start != inspectDOMRows+2 {
		t.Fatal("insertion shifted the selected page")
	}
	third := page(second.DOM.NextRef, second.commit)
	prev := page(third.DOM.PrevRef, third.commit)
	if prev.DOM.Rows[0].Ref != second.DOM.Rows[0].Ref {
		t.Fatal("previous page skipped its anchor")
	}
	target.Eval(`document.body.innerHTML='<aside></aside>'`)
	if page(second.DOM.NextRef, second.commit).DOM.Start != 1 {
		t.Fatal("removed anchor did not return to first page")
	}
	target.load("data:text/html,<p>New document</p>")
	if page(first.DOM.NextRef, first.commit).DOM.Start != 1 {
		t.Fatal("navigation retained old page")
	}
}
