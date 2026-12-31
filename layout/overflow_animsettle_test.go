package layout_test

// Adapted from reproductions written by Gemini Neon (review of the
// overflow base-transform change).

import (
	"testing"
	"time"

	"browser/anim"
	"browser/css"
	"browser/dom"
	"browser/html"
	"browser/layout"
	"browser/resource"
	"browser/style"
)

// TestOverflowAnimatedTransformNoneFrame checks that a box whose
// animation currently samples transform: none still counts with its base
// transform (the scroll range must not flicker on that frame).
func TestOverflowAnimatedTransformNoneFrame(t *testing.T) {
	src := `<!doctype html><style>
body{margin:0}
#sc{overflow:auto;width:200px;height:100px}
#el{width:100px;height:100px;transform:none;animation:x 1s}
</style><div id=sc><div id=el></div></div>`
	doc := html.ParseString(src, html.ParseOptions{})
	r := style.NewResolver(doc)
	el := doc.GetElementByID("el")
	docBase := html.ParseString(`<!doctype html><style>#el{transform:translateY(300px)}</style><div id=el></div>`, html.ParseOptions{})
	baseStyle := style.NewResolver(docBase).Style(docBase.GetElementByID("el"))
	r.TransformBase = func(n *dom.Node) (*css.ComputedStyle, bool) {
		if n == el {
			return baseStyle, true
		}
		return nil, false
	}
	tr := layout.Layout(doc, r, resource.Null{}, layout.Viewport{W: 400, H: 300, DPR: 1})
	if _, sh, _, ch := tr.ScrollInfo(doc.GetElementByID("sc")); sh <= ch+0.5 {
		t.Errorf("scrollHeight %v, clientHeight %v: the base translateY(300px) was not counted", sh, ch)
	}
}

// TestOverflowAnimatedTransformSettles checks that when a forwards-filling
// transform animation ends on the value it already showed, the timeline
// still reports the element and overflow then counts the final transform.
func TestOverflowAnimatedTransformSettles(t *testing.T) {
	src := `<!doctype html><style>
body{margin:0}
@keyframes slide { 0% { transform: translateY(0px); } 50%, 100% { transform: translateY(300px); } }
#sc{overflow:auto;width:200px;height:100px}
#box{width:100px;height:100px;animation:slide 1s linear forwards}
</style><div id=sc><div id=box></div></div>`
	doc := html.ParseString(src, html.ParseOptions{})
	r := style.NewResolver(doc)
	tl := anim.New()
	tl.SetResolver(r)
	r.Override = tl.Apply
	r.TransformBase = tl.LiveTransformBase
	vp := layout.Viewport{W: 400, H: 300, DPR: 1}
	tr := layout.Layout(doc, r, resource.Null{}, vp)
	// (as engine updateAnimations and render.go)
	step := func(at time.Duration) bool {
		changed := tl.Update(doc, r, at)
		if changed {
			r.RestyleElements(tl.Dirty())
			if tl.TakeTransformSettled() || !tr.RestylePaint(r.PaintChanges()) {
				tr = layout.Relayout(tr, doc, r, resource.Null{}, vp)
			}
		}
		return changed
	}
	step(0)
	step(600 * time.Millisecond)
	sc := doc.GetElementByID("sc")
	if _, sh, _, ch := tr.ScrollInfo(sc); sh > ch+0.5 {
		t.Errorf("while running: scrollHeight %v over clientHeight %v (base transform expected)", sh, ch)
	}
	if !step(1100 * time.Millisecond) {
		t.Errorf("the settled animation was not reported changed")
	}
	if _, sh, _, ch := tr.ScrollInfo(sc); sh <= ch+0.5 {
		t.Errorf("settled: scrollHeight %v, clientHeight %v: the final translateY(300px) was not counted", sh, ch)
	}
}
