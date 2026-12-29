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

func TestRoundedBorderJoins(t *testing.T) {
	for _, tc := range []struct {
		name, style string
		red, blue   [][2]int
	}{
		{"top only", "border-top:20px solid red;border-radius:30px",
			[][2]int{{5, 17}, {94, 17}}, nil},
		{"unequal widths", "border:20px solid red;border-left:1px solid blue;border-radius:30px",
			[][2]int{{5, 17}, {5, 122}}, [][2]int{{0, 70}}},
		{"sharp inner corner", "border:5px solid blue;border-top:30px solid red;border-top-left-radius:20px",
			[][2]int{{8, 21}}, [][2]int{{2, 27}}},
		{"normalized inner radius", "width:50px;height:80px;border:5px solid red;border-left-color:blue;border-right-width:40px;border-top-left-radius:70px",
			[][2]int{{58, 64}}, [][2]int{{2, 75}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := paintDoc(t, `<!doctype html><style>body{margin:0;background:white}div{width:100px;height:100px;`+tc.style+`}</style><div></div>`, 150, 150)
			for _, pt := range tc.red {
				if c := img.RGBAAt(pt[0], pt[1]); c.R < 240 || c.G > 15 || c.B > 15 {
					t.Errorf("expected red at %v, got %v", pt, c)
				}
			}
			for _, pt := range tc.blue {
				if c := img.RGBAAt(pt[0], pt[1]); c.B < 240 || c.G > 15 || c.R > 15 {
					t.Errorf("expected blue at %v, got %v", pt, c)
				}
			}
		})
	}
}
