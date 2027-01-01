package svg

import (
	"testing"

	"browser/internal/geom"
	"browser/style"
)

// animBounds attaches a timeline to a resolver for src, advances it to
// time now and returns AnimatedBounds of the root in a 400x400 viewport.
func animBounds(t *testing.T, src string, now float64) ([]geom.Rect, bool) {
	t.Helper()
	doc := parseSVG(t, src)
	rs := style.NewResolver(doc)
	tl := NewTimeline()
	AttachTimeline(rs, tl)
	tl.Update(doc, 0)
	tl.Update(doc, now)
	return AnimatedBounds(doc.DocumentElement(), rs, nil, geom.RectXYWH(0, 0, 400, 400))
}

func TestAnimatedBoundsCircle(t *testing.T) {
	rs, ok := animBounds(t, `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400">
<path d="M0,0 L400,400" stroke="red"/>
<g><circle cx="100" cy="100" r="5" fill="lime" stroke="black" stroke-width="4"><animate attributeName="r" values="5;15" dur="1s" fill="freeze"/></circle></g></svg>`, 2)
	if !ok || len(rs) != 1 {
		t.Fatalf("bounds %v, %v", rs, ok)
	}
	// r 15 plus the stroke (miter-inflated, the default join), plus
	// anti-aliasing: covers 83..117, far less than the 400 px root
	if r := rs[0]; r.Min.X > 83 || r.Max.X < 117 || r.W() > 60 {
		t.Errorf("bounds %v, want about 75..125", r)
	}
}

// A large miter limit extends the bounds as far as the stroker may paint.
func TestAnimatedBoundsMiter(t *testing.T) {
	rs, ok := animBounds(t, `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400">
<polyline points="100,100 200,105 100,110" fill="none" stroke="black" stroke-width="10" stroke-miterlimit="20">
<animate attributeName="stroke-opacity" values="1;0" dur="1s" fill="freeze"/></polyline></svg>`, 0.5)
	if !ok || len(rs) != 1 {
		t.Fatalf("bounds %v, %v", rs, ok)
	}
	if r := rs[0]; r.Max.X < 200+5*20 {
		t.Errorf("bounds %v do not cover the miter tip (x up to 300)", r)
	}
}

// Shapes whose changes reach beyond their own bounds are not bounded.
func TestAnimatedBoundsRefused(t *testing.T) {
	anim := `<animate attributeName="cx" values="100;150" dur="1s" fill="freeze"/>`
	for name, src := range map[string]string{
		"fill-box group":  `<g style="transform-box:fill-box;transform-origin:50% 50%" transform="rotate(30)"><circle cx="100" cy="100" r="5">` + anim + `</circle><rect x="10" y="10" width="20" height="20"/></g>`,
		"clipped group":   `<clipPath id="c" clipPathUnits="objectBoundingBox"><rect width=".5" height=".5"/></clipPath><g clip-path="url(#c)"><circle cx="100" cy="100" r="5">` + anim + `</circle><rect x="10" y="10" width="20" height="20"/></g>`,
		"backdrop filter": `<filter id="b"><feOffset in="BackgroundImage" dx="150"/></filter><circle cx="100" cy="100" r="5">` + anim + `</circle><rect width="400" height="400" fill="none" filter="url(#b)"/>`,
		"filtered":        `<filter id="f"><feGaussianBlur stdDeviation="5"/></filter><g filter="url(#f)"><circle cx="100" cy="100" r="5">` + anim + `</circle></g>`,
		"referenced":      `<circle id="dot" cx="100" cy="100" r="5">` + anim + `</circle><use href="#dot" x="50"/>`,
		"in defs":         `<defs><circle cx="100" cy="100" r="5">` + anim + `</circle></defs>`,
		"markers":         `<marker id="m"><circle r="2"/></marker><path d="M10,10 L50,50" stroke="black" marker-end="url(#m)"><animate attributeName="stroke-width" values="1;5" dur="1s"/></path>`,
		"text":            `<text x="10" y="10">hi<animate attributeName="x" values="10;50" dur="1s"/></text>`,
		"class":           `<circle cx="100" cy="100" r="5"><set attributeName="class" to="big" begin="0s"/></circle>`,
	} {
		_, ok := animBounds(t, `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400">`+src+`</svg>`, 0.5)
		if ok {
			t.Errorf("%s: bounded", name)
		}
	}
}

// A horizontal line paints its stroke although its fill box is empty.
func TestAnimatedBoundsFlatLine(t *testing.T) {
	rs, ok := animBounds(t, `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400">
<line x1="50" y1="100" x2="250" y2="100" stroke="black" stroke-width="6">
<animate attributeName="stroke-opacity" values="1;0" dur="1s" fill="freeze"/></line></svg>`, 0.5)
	if !ok || len(rs) != 1 {
		t.Fatalf("bounds %v, %v", rs, ok)
	}
	if r := rs[0]; r.Min.Y > 97 || r.Max.Y < 103 || r.Min.X > 50 || r.Max.X < 250 {
		t.Errorf("bounds %v do not cover the stroke (50..250 x 97..103)", r)
	}
}
