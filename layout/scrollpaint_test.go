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
