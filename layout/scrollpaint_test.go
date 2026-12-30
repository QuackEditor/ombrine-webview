package layout

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"browser/internal/geom"
)

func TestFractionalScrollMovesLinesTogether(t *testing.T) {
	for _, dpr := range []float64{1, 1.25, 1.5, 2} {
		p := layoutHTML(t, `<!doctype html><style>body{margin:0}#chat{height:160px;overflow:auto;font:12.5px/1.5 sans-serif}</style><div id="chat">`+strings.Repeat("Wavy lines<br>", 24)+"</div>", 200, 160)
		p.tr.vp.DPR = dpr
		chat := p.doc.GetElementByID("chat")
		w, h := int(200*dpr), int(160*dpr)
		paint := func(y float64) []byte {
			p.tr.SetScroll(chat, 0, y)
			img := paintWith(t, p, w, h, geom.Scale(dpr, dpr), geom.RectXYWH(0, 0, 200, 160))
			if _, got := p.tr.ScrollPosition(chat); got != y {
				t.Fatalf("scrollTop = %g, want %g", got, y)
			}
			return img.Pix
		}
		initial := paint(0)
		// Compare the text away from clipped edges and the scrollbar.
		for _, dy := range []float64{0.375, 1.75, 9.25, 4.625, 0.125} {
			frame := paint(dy / dpr)
			shift := int(math.Round(dy))
			for row := 10; row < h-20; row++ {
				a, b := 4*w*row, 4*w*(row+shift)
				if !bytes.Equal(frame[a:a+4*w/2], initial[b:b+4*w/2]) {
					t.Errorf("DPR %g, scroll %g device pixels: row %d differs from translated text", dpr, dy, row)
					break
				}
			}
		}
	}
}

func TestFractionalScrollPaintSpace(t *testing.T) {
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0} #sc{overflow:hidden;height:100px;transform-origin:0 0;transform:scale(.5,10)}
#child{width:300px;height:200.6px;background:red;transform:translateX(0)}
</style><div id=sc><div id=child>text</div></div>`, 200, 160)
	p.tr.vp.DPR = 1
	sc, child := p.doc.GetElementByID("sc"), p.doc.GetElementByID("child")
	initial := p.tr.CaretRect(child, 0)
	p.tr.SetScroll(sc, 1.4, .44)
	if r, ok := p.tr.BorderBox(child); !ok || math.Abs(r.Min.Y+4.4) > 1e-6 || math.Abs(r.Min.X+.7) > 1e-6 {
		t.Fatalf("exact border box = %v", r)
	}
	if r := p.tr.CaretRect(child, 0); r != initial.Translate(-1, -4) {
		t.Errorf("caret = %v, want %v", r, initial.Translate(-1, -4))
	}
	if l, ok := p.tr.TransformLayerInfo(child); !ok || l.ParentWorld.E != -1 || l.ParentWorld.F != -4 {
		t.Errorf("layer parent = %v, ok=%v", l.ParentWorld, ok)
	}
}

func TestFractionalScrollLimit(t *testing.T) {
	p := layoutHTML(t, `<style>#sc{overflow:hidden;height:100px}</style><div id=sc><div id=child style="height:200.6px">text</div></div>`, 200, 160)
	p.tr.vp.DPR = 1
	sc, child := p.doc.GetElementByID("sc"), p.doc.GetElementByID("child")
	initial := p.tr.CaretRect(child, 0)
	p.tr.SetScroll(sc, 0, 101)
	if _, y := p.tr.ScrollPosition(sc); math.Abs(y-100.6) > 1e-6 {
		t.Fatalf("scrollTop = %g", y)
	}
	if r := p.tr.CaretRect(child, 0); r != initial.Translate(0, -100) {
		t.Errorf("caret = %v, want %v", r, initial.Translate(0, -100))
	}
}
