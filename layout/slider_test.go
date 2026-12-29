package layout

import (
	"fmt"
	"testing"

	"browser/resource"
)

func TestRangePartPaint(t *testing.T) {
	for _, value := range []int{0, 50, 100} {
		src := fmt.Sprintf(`<!doctype html><style>
 body{margin:0;background:white}
 input{appearance:none;display:block;margin:0;padding:0;border:0;width:220px;height:30px;--accent:red;--position:calc(10px + (100%% - 20px) * %g)}
 input::-webkit-slider-runnable-track{height:6px;border-radius:3px;background:linear-gradient(to right,var(--accent) var(--position),blue var(--position))}
 input::-webkit-slider-thumb{appearance:none;width:20px;height:20px;margin-top:-7px;background:lime;border:2px solid black;border-radius:50%%;box-shadow:0 0 0 1px red}
 </style><input type=range value="%d">`, float64(value)/100, value)
		img := paintDoc(t, src, 220, 30)
		x := 10 + 2*value
		absDiff := func(a, b uint8) uint8 { return max(a, b) - min(a, b) }
		check := func(px, py int, red, green, blue uint8) {
			t.Helper()
			c := img.RGBAAt(px, py)
			// Allow antialiasing at the edge of the circular shadow.
			if absDiff(c.R, red) > 15 || absDiff(c.G, green) > 15 || absDiff(c.B, blue) > 15 {
				t.Errorf("value %d at %d,%d = %v, want rgb(%d,%d,%d)", value, px, py, c, red, green, blue)
			}
		}
		check(x, 15, 0, 255, 0)
		check(x, 6, 0, 0, 0)
		check(x, 4, 255, 0, 0)
		for _, px := range []int{40, 180} {
			if px < x {
				check(px, 15, 255, 0, 0)
			} else {
				check(px, 15, 0, 0, 255)
			}
		}
	}
}

func TestSliderGeometry(t *testing.T) {
	const base = `<!doctype html><style>body{margin:0;background:white}
 input{appearance:none;display:block;margin:20px;padding:0;border:0;width:40px;height:20px}
 input::-webkit-slider-thumb{appearance:none;width:10px;height:10px;background:lime}`
	for _, tc := range []struct {
		name, css string
		x, y      int
	}{
		{"margin without track", "input::-webkit-slider-thumb{margin-top:10px}", 55, 42},
		{"oversized thumb", "input::-webkit-slider-thumb{width:60px}", 75, 30},
		{"negative track", "input::-webkit-slider-runnable-track{height:calc(-40px)}", 55, 37},
		{"Firefox selectors", `input::-webkit-slider-runnable-track{height:4px}
   input::-webkit-slider-thumb{margin-top:-10px}
   input::-moz-range-thumb{margin:0}
   input::-moz-range-track{height:30px}
   input::-moz-range-thumb,input::-webkit-slider-thumb{background:red}`, 55, 21},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := paintDoc(t, base+tc.css+`</style><input type=range value=100>`, 100, 70)
			if got := rgbAt(img, tc.x, tc.y); got != [3]uint8{0, 255, 0} {
				t.Errorf("thumb pixel %v, want lime", got)
			}
		})
	}
}

func TestSliderHoverDamage(t *testing.T) {
	doc, r, tr, vp := sbPage(t, `<!doctype html><style>
 input{appearance:none;display:block;margin:0;padding:0;border:0;width:200px;height:6px}
 input::-webkit-slider-runnable-track{height:6px;box-shadow:0 -4px 0 10px lime}
 input:hover::-webkit-slider-runnable-track{height:80px}
 </style><input id=r type=range>`)
	rangeInk := func(tr *Tree) VolatileRect {
		for _, v := range tr.VolatileItems() {
			if v.Rect.H() > 10 { // skip the input background
				return v
			}
		}
		t.Fatal("missing range content")
		return VolatileRect{}
	}
	before := rangeInk(tr)
	doc.SetHover(doc.GetElementByID("r"))
	r.Settle()
	tr = Relayout(tr, doc, r, resource.Null{}, vp)
	after := rangeInk(tr)
	if after.Sig == before.Sig || after.Rect.Min.Y > before.Rect.Min.Y-30 {
		t.Errorf("track resize did not update damage: %+v -> %+v", before, after)
	}
}
