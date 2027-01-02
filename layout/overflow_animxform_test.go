package layout

import (
	"testing"

	"browser/css"
	"browser/dom"
	"browser/html"
	"browser/resource"
	"browser/style"
)

// TestOverflowAnimatedTransformBase checks that a box whose transform a
// running animation drives counts in its scroller's scrollable overflow
// with its base transform (style.Resolver.TransformBase): a turning
// spinner must not give its container a scroll range that changes every
// frame.
func TestOverflowAnimatedTransformBase(t *testing.T) {
	src := `<!doctype html><style>
body{margin:0}
#sc{overflow:auto;width:200px;height:100px}
#sp{width:100px;height:100px;transform:rotate(45deg);animation:spin 1s infinite}
</style><div id=sc><div id=sp></div></div>`
	for _, animated := range []bool{false, true} {
		doc := html.ParseString(src, html.ParseOptions{})
		r := style.NewResolver(doc)
		sp := doc.GetElementByID("sp")
		if animated {
			r.TransformBase = func(n *dom.Node) (*css.ComputedStyle, bool) {
				if n != sp {
					return nil, false
				}
				base := r.Style(n).CloneSharedRare()
				base.Transform = nil
				return base, true
			}
		}
		tr := Layout(doc, r, resource.Null{}, Viewport{W: 400, H: 300, DPR: 1})
		if tr.err != nil {
			t.Fatal(tr.err)
		}
		_, sh, _, ch := tr.ScrollInfo(doc.GetElementByID("sc"))
		if animated && sh > ch+0.5 {
			t.Errorf("animated: scrollHeight %v > clientHeight %v (rotated extent counted)", sh, ch)
		}
		if !animated && sh <= ch+0.5 {
			t.Errorf("static: scrollHeight %v, want the rotated extent over %v", sh, ch)
		}
	}
}
