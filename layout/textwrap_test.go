package layout

import "testing"

func lineWidths(t *testing.T, p *page, id string) []float64 {
	t.Helper()
	b := p.tr.BoxOf(p.doc.GetElementByID(id))
	if b == nil {
		t.Fatalf("#%s: no box", id)
	}
	var w []float64
	for _, ln := range b.lines {
		w = append(w, ln.width)
	}
	return w
}

// text-wrap: balance evens out a heading's lines without adding one.
func TestTextWrapBalance(t *testing.T) {
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0;font:20px/1 monospace}
div{width:400px}
.b{text-wrap:balance}
</style><div id=hg>The quickest brown fox jumped over the dog</div>
<div id=hb class=b>The quickest brown fox jumped over the dog</div>`, 800, 600)
	hg, hb := lineWidths(t, p, "hg"), lineWidths(t, p, "hb")
	if len(hg) != 2 || len(hb) != 2 {
		t.Fatalf("heading lines: greedy %v, balance %v", hg, hb)
	}
	if hb[0] >= hg[0] {
		t.Errorf("balance kept the greedy first line: %v vs %v", hb, hg)
	}
	if d, g := abs(hb[0]-hb[1]), abs(hg[0]-hg[1]); d >= g {
		t.Errorf("balance did not even out the lines: %v vs greedy %v", hb, hg)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
