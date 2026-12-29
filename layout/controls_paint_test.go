package layout

import (
	"fmt"
	"testing"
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

func TestRoundedBorderSpinner(t *testing.T) {
	img := paintDoc(t, `<!doctype html><style>body{margin:0;background:white}div{width:32px;height:32px;border:4px solid red;border-right-color:transparent;border-radius:50%}</style><div></div>`, 40, 40)
	for _, pt := range [][2]int{{7, 7}, {6, 8}, {8, 6}, {31, 6}, {6, 31}, {31, 33}, {33, 20}, {20, 20}} {
		c := img.RGBAAt(pt[0], pt[1])
		if red := c.G < 60; red != (pt[1] != 20) {
			t.Errorf("at %v: %v", pt, c)
		}
	}
}
