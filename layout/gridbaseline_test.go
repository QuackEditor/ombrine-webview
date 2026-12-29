package layout

import "testing"

// A grid none of whose items has a baseline takes it from the border box of
// its first item (CSS Grid 2, Grid Container Baselines), not from its own
// bottom margin edge.
func TestGridSynthesizedBaseline(t *testing.T) {
	p := layoutHTML(t, `<!doctype html><style>body{margin:0;font:20px/20px monospace}
.g{display:inline-grid;grid-template-rows:30px 30px}i{height:20px;width:10px}
span{display:inline-block;width:10px;height:10px;vertical-align:baseline}</style>
<div><span id=ref></span><div class=g><i id=item></i><i></i></div></div>
<div><span id=refe></span><div class=g id=empty style="height:50px;width:10px"></div></div>
<div><span id=refc></span><div class=g id=contained style="contain:layout"><i></i><i></i></div></div>`, 800, 600)
	if ref, item := p.box("ref").Max.Y, p.box("item").Max.Y; !near(ref, item) {
		t.Errorf("baseline %v, want the first item's bottom %v", ref, item)
	}
	if ref, g := p.box("refe").Max.Y, p.box("empty").Max.Y; !near(ref, g) {
		t.Errorf("grid without items: baseline %v, want its bottom %v", ref, g)
	}
	if ref, g := p.box("refc").Max.Y, p.box("contained").Max.Y; !near(ref, g) {
		t.Errorf("grid with layout containment: baseline %v, want its bottom %v", ref, g)
	}
}
