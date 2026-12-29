package layout

import (
	"fmt"
	"testing"
)

// A table that is a grid item fills its area unless justify-self, an auto
// margin, its own width or max-width, or a height with an aspect-ratio says
// otherwise. Widths are read from the only cell.
func TestTableGridItemStretch(t *testing.T) {
	const src = `<!doctype html><style>body{margin:0}div.g{display:grid;width:400px}
table{border-spacing:0}td{padding:0;width:auto}</style>
<div class=g><table><tr><td id=plain>x</table></div>
<div class=g><div style="display:table"><div id=css style="display:table-cell">x</div></div></div>
<div class=g style="justify-items:stretch"><table style="justify-self:auto"><tr><td id=stretch>x</table></div>
<div class=g><table style="margin:0 10px"><tr><td id=margin>x</table></div>
<div class=g><table style="max-width:200px"><tr><td id=max>x</table></div>
<div class=g><table style="max-width:200px;box-sizing:content-box;border:40px solid;border-collapse:collapse"><tr><td id=collapsed>x</table></div>
<div class=g><table style="width:200px;box-sizing:content-box;border:40px solid;border-collapse:collapse"><tr><td id=collapsedwidth>x</table></div>
<div class=g><table style="table-layout:fixed"><tr><td id=auto1>x<td id=auto2>xxxxxxxxxxxxxxxxxxxx</table></div>
<div class=g><table style="justify-self:start"><tr><td id=start>x</table></div>
<div class=g style="justify-items:center"><table><tr><td id=center>x</table></div>
<div class=g><table style="margin-left:auto"><tr><td id=auto>x</table></div>
<div class=g><table style="height:30px;aspect-ratio:2"><tr><td id=ratio>x</table></div>
<div class=g><table style="aspect-ratio:2"><tr><td id=ratioauto>x</table></div>
<div class=g><table style="width:100px"><tr><td id=fixed>x</table></div>
<table><tr><td id=block>x</table>`
	p := layoutHTML(t, src, 800, 600)
	for _, c := range []struct {
		id string
		w  float64
	}{{"plain", 400}, {"css", 400}, {"stretch", 400}, {"margin", 380}, {"max", 200}, {"ratioauto", 400}, {"fixed", 100}} {
		if w := p.box(c.id).W(); !near(w, c.w) {
			t.Errorf("#%s width %v, want %v", c.id, w, c.w)
		}
	}
	if w := p.box("collapsed").W(); !near(w, p.box("collapsedwidth").W()) {
		t.Errorf("#collapsed width %v, want %v as with width: 200px", w, p.box("collapsedwidth").W())
	}
	// an auto width keeps the automatic table layout: columns fit their text
	if a, b := p.box("auto1").W(), p.box("auto2").W(); !near(a+b, 400) || a*4 > b {
		t.Errorf("table-layout: fixed columns %v and %v, want 400 in all, shared out by content", a, b)
	}
	shrunk := p.box("block").W()
	for _, id := range []string{"start", "center", "auto", "ratio"} {
		if w := p.box(id).W(); !near(w, shrunk) {
			t.Errorf("#%s width %v, want the table's own %v", id, w, shrunk)
		}
	}
}

// min-width and max-width content keywords hold a stretched table as they
// hold any other grid item.
func TestTableGridItemStretchKeywords(t *testing.T) {
	for _, c := range []struct {
		style string
		areaW int
		like  string // the style of a block with the wanted width
	}{
		{"max-width:min-content", 400, "width:min-content"},
		{"max-width:max-content", 400, "width:max-content"},
		{"max-width:fit-content", 400, "width:max-content"},
		{"max-width:fit-content", 50, "width:50px"},
		{"max-width:fit-content", 10, "width:min-content"},
		{"min-width:max-content;max-width:20px", 400, "width:max-content"},
		{"min-width:fit-content;max-width:20px", 50, "width:50px"},
		{"min-width:min-content;max-width:10px", 400, "width:min-content"},
	} {
		p := layoutHTML(t, fmt.Sprintf(`<!doctype html><style>body{margin:0;font:10px monospace}div.g{display:grid;width:%dpx}
table{border-spacing:0}td{padding:0}</style>
<div class=g><table style="%s"><tr><td id=cell>aa bb cc dd ee</table></div>
<div id=want style="%s">aa bb cc dd ee</div>`, c.areaW, c.style, c.like), 800, 600)
		if w, want := p.box("cell").W(), p.box("want").W(); !near(w, want) {
			t.Errorf("%s in %dpx: width %v, want %v", c.style, c.areaW, w, want)
		}
	}
}
