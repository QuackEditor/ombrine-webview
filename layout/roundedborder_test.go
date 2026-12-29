package layout

import "testing"

func TestRoundedBorderSpinner(t *testing.T) {
	img := paintDoc(t, `<!doctype html><style>body{margin:0;background:white}div{width:32px;height:32px;border:4px solid red;border-right-color:transparent;border-radius:50%}</style><div></div>`, 40, 40)
	// Sample the curved sides and the join between two red arcs.
	for _, pt := range [][2]int{{7, 7}, {6, 8}, {8, 6}, {31, 6}, {6, 31}, {31, 33}} {
		if c := img.RGBAAt(pt[0], pt[1]); c.R < 240 || c.G > 60 || c.B > 60 {
			t.Errorf("expected a continuous red arc at %v, got %v", pt, c)
		}
	}
	// The transparent right edge and the center must stay clear.
	for _, x := range []int{38, 20} {
		if c := img.RGBAAt(x, 20); c.R < 240 || c.G < 240 || c.B < 240 {
			t.Errorf("expected white at (%d,20), got %v", x, c)
		}
	}
}
