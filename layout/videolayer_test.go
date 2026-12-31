package layout

import (
	"image"
	"image/color"
	"testing"

	"browser/dom"
	"browser/gfx"
	"browser/html"
	"browser/internal/geom"
	"browser/resource"
	"browser/style"
)

type hwVideoRes struct {
	resource.Null
	w, h   int
	hwNode map[*dom.Node]bool
}

func (r *hwVideoRes) MediaFrame(*dom.Node) image.Image                         { return pattern(r.w, r.h) }
func (r *hwVideoRes) MediaSize(*dom.Node) (int, int)                           { return r.w, r.h }
func (r *hwVideoRes) MediaState(*dom.Node) uint64                              { return 1 }
func (r *hwVideoRes) PaintMediaOverlay(*gfx.Canvas, *dom.Node, geom.Rect) bool { return false }
func (r *hwVideoRes) MediaHardwareLayer(n *dom.Node) bool                      { return r.hwNode[n] }

func layoutVideoTest(t *testing.T, markup string, res *hwVideoRes) (*dom.Document, *Tree) {
	t.Helper()
	doc := html.ParseString(markup, html.ParseOptions{})
	sr := style.NewResolver(doc)
	vp := Viewport{W: 400, H: 300, DPR: 1}
	tr := Layout(doc, sr, res, vp)
	return doc, tr
}

func TestVideoLayerEligibilityRules(t *testing.T) {
	cases := []struct {
		name     string
		html     string
		wantElig bool
		wantVis  bool
		wantWhy  string
	}{
		{
			name:     "plain visible video",
			html:     `<body style="margin:0"><video style="display:block;width:320px;height:180px"></video></body>`,
			wantElig: true,
			wantVis:  true,
		},
		{
			name:     "translate and positive scale allowed",
			html:     `<body style="margin:0"><video style="display:block;width:160px;height:90px;transform:translate(20px,10px) scale(2)"></video></body>`,
			wantElig: true,
			wantVis:  true,
		},
		{
			name:     "rotation falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;transform:rotate(15deg)"></video></body>`,
			wantElig: false,
			wantWhy:  "transform",
		},
		{
			name:     "skew falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;transform:skewX(10deg)"></video></body>`,
			wantElig: false,
			wantWhy:  "transform",
		},
		{
			name:     "negative scale flip falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;transform:scaleX(-1)"></video></body>`,
			wantElig: false,
			wantWhy:  "transform",
		},
		{
			name:     "opacity below 1 falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;opacity:0.5"></video></body>`,
			wantElig: false,
			wantWhy:  "opacity",
		},
		{
			name:     "ancestor opacity below 1 falls back",
			html:     `<body style="margin:0"><div style="opacity:0.8"><video style="display:block;width:200px;height:100px"></video></div></body>`,
			wantElig: false,
			wantWhy:  "opacity",
		},
		{
			name:     "css filter falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;filter:blur(4px)"></video></body>`,
			wantElig: false,
			wantWhy:  "filter",
		},
		{
			name:     "clip-path falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;clip-path:circle(50%)"></video></body>`,
			wantElig: false,
			wantWhy:  "clip-path",
		},
		{
			name:     "mix-blend-mode falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;mix-blend-mode:multiply"></video></body>`,
			wantElig: false,
			wantWhy:  "mix-blend-mode",
		},
		{
			name:     "border-radius on video",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;border-radius:12px"></video></body>`,
			wantElig: true,
			wantVis:  true,
		},
		{
			name:     "rounded overflow ancestor clip",
			html:     `<body style="margin:0"><div style="overflow:hidden;border-radius:12px;width:200px;height:100px"><video style="display:block;width:200px;height:100px"></video></div></body>`,
			wantElig: true,
			wantVis:  true,
		},
		{
			name:     "visibility hidden falls back",
			html:     `<body style="margin:0"><video style="display:block;width:200px;height:100px;visibility:hidden"></video></body>`,
			wantElig: false,
			wantWhy:  "visibility-hidden",
		},
		{
			name:     "offscreen below viewport is eligible but not visible",
			html:     `<body style="margin:0"><div style="height:500px"></div><video style="display:block;width:200px;height:100px"></video></body>`,
			wantElig: true,
			wantVis:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := &hwVideoRes{w: 320, h: 180}
			_, tr := layoutVideoTest(t, tc.html, res)
			cands := tr.VideoLayerCandidates(2.0, 0, 0, 800, 600)
			if len(cands) != 1 {
				t.Fatalf("got %d candidates, want 1", len(cands))
			}
			c := cands[0]
			if c.Eligible != tc.wantElig {
				t.Errorf("Eligible = %v (reason %q), want %v", c.Eligible, c.Reason, tc.wantElig)
			}
			if tc.wantWhy != "" && c.Reason != tc.wantWhy {
				t.Errorf("Reason = %q, want %q", c.Reason, tc.wantWhy)
			}
			if tc.wantElig && c.Visible != tc.wantVis {
				t.Errorf("Visible = %v (dst=%v clip=%v), want %v", c.Visible, c.Dst, c.Clip, tc.wantVis)
			}
		})
	}
}

func TestVideoLayerObjectFitAndHolePunch(t *testing.T) {
	markup := `<body style="margin:0;background:#ffffff">
		<div style="position:relative;width:200px;height:200px">
			<video id="v" style="display:block;width:200px;height:200px;object-fit:cover"></video>
			<div style="position:absolute;left:10px;top:10px;width:40px;height:20px;background:#ff0000"></div>
		</div>
	</body>`
	res := &hwVideoRes{w: 320, h: 160, hwNode: map[*dom.Node]bool{}}
	doc, tr := layoutVideoTest(t, markup, res)
	cands := tr.VideoLayerCandidates(1.0, 0, 0, 400, 300)
	if len(cands) != 1 || !cands[0].Eligible || !cands[0].Visible {
		t.Fatalf("unexpected candidates: %+v", cands)
	}
	// 2:1 video with object-fit:cover in 200x200 box -> dst is 400x200 centered at (-100,0)-(300,200), clipped to (0,0)-(200,200).
	if want := image.Rect(-100, 0, 300, 200); cands[0].Dst != want {
		t.Errorf("object-fit:cover Dst = %v, want %v", cands[0].Dst, want)
	}
	if want := image.Rect(0, 0, 200, 200); cands[0].Clip != want {
		t.Errorf("object-fit:cover Clip = %v, want %v", cands[0].Clip, want)
	}

	// Mark node as active hardware layer and paint: video hole must be transparent (A=0),
	// red overlay on top must be opaque red, and outside background must stay opaque white.
	vnode := doc.GetElementByID("v")
	res.hwNode[vnode] = true
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	c := gfx.NewCanvas(img)
	tr.Paint(c, geom.RectXYWH(0, 0, 400, 300))

	if got := img.RGBAAt(100, 100); got != (color.RGBA{0, 0, 0, 0}) {
		t.Errorf("video hole pixel (100,100) = %v, want transparent {0,0,0,0}", got)
	}
	if got := img.RGBAAt(20, 20); got != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("overlay pixel (20,20) = %v, want opaque red {255,0,0,255}", got)
	}
	if got := img.RGBAAt(250, 100); got != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("outside pixel (250,100) = %v, want opaque white", got)
	}
}

func TestVideoLayerRoundedHole(t *testing.T) {
	for _, tc := range []struct {
		name, outer, inner string
		base               bool
	}{
		{"video", "", "border-radius:30px", true},
		{"ancestor", "overflow:hidden;border-radius:30px", "", true},
		{"fixed", "position:fixed;top:0;left:0", "border-radius:30px", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &hwVideoRes{w: 200, h: 100, hwNode: map[*dom.Node]bool{}}
			doc, tr := layoutVideoTest(t, `<body style="margin:0;background:white"><div style="width:200px;height:100px;`+tc.outer+`"><video id="v" style="display:block;width:200px;height:100px;`+tc.inner+`"></video></div></body>`, res)
			res.hwNode[doc.GetElementByID("v")] = true
			c := tr.VideoLayerCandidates(1, 0, 0, 400, 300)
			if len(c) != 1 || !c[0].Eligible {
				t.Fatalf("unexpected candidates %+v", c)
			}
			view := geom.RectXYWH(0, 0, 400, 300)
			if _, ok := tr.PaintLayers(view, 0, 0); !ok || (tr.VideoPaintLayer(c[0]) == 0) != tc.base {
				t.Fatalf("incorrect video layer, split=%v", ok)
			}
			img := image.NewRGBA(image.Rect(0, 0, 400, 300))
			for i := range img.Pix {
				img.Pix[i] = 255
			}
			captured := image.NewRGBA(img.Rect)
			copy(captured.Pix, img.Pix)
			region := tr.CaptureVideoClear(c[0], gfx.NewCanvas(img), geom.Identity)
			region.Clear(captured)
			tr.Paint(gfx.NewCanvas(img), view)
			for y := 0; y < 100; y++ {
				for x := 0; x < 200; x++ {
					if got, want := captured.RGBAAt(x, y), img.RGBAAt(x, y); got != want {
						t.Fatalf("clear at (%d,%d) = %v, painted %v", x, y, got, want)
					}
				}
			}
			for _, pt := range []image.Point{{1, 1}, {198, 1}, {1, 98}, {198, 98}} {
				if got := img.RGBAAt(pt.X, pt.Y).A; got != 255 {
					t.Errorf("corner %v alpha=%d", pt, got)
				}
			}
			if got := img.RGBAAt(100, 50).A; got != 0 {
				t.Errorf("center alpha=%d", got)
			}
		})
	}
}

func TestVideoLayerBackdropControls(t *testing.T) {
	const video = `<body style="margin:0"><video style="display:block;width:200px;height:100px"></video>`
	const button = `<div style="position:absolute;top:5px;width:25px;height:25px;backdrop-filter:blur(4px);left:`
	for _, tc := range []struct {
		name, overlay string
		eligible      bool
	}{
		{"small blur", button + `5px"></div>`, true},
		{"combined area", button + `5px"></div>` + button + `50px"></div>`, false},
		{"straddles edge", button + `190px"></div>`, false},
		{"large blur", `<div style="position:absolute;inset:0;backdrop-filter:blur(2px)"></div>`, false},
		{"other filter", `<div style="position:absolute;top:5px;left:5px;width:20px;height:20px;backdrop-filter:invert(1)"></div>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, tr := layoutVideoTest(t, video+tc.overlay, &hwVideoRes{w: 200, h: 100})
			c := tr.VideoLayerCandidates(1, 0, 0, 400, 300)
			if len(c) != 1 || c[0].Eligible != tc.eligible || (!tc.eligible && c[0].Reason != "overlay-backdrop-filter") {
				t.Fatalf("unexpected candidates %+v", c)
			}
		})
	}
}

func TestVideoLayerScrollClipMatchesFreshLayout(t *testing.T) {
	res := &hwVideoRes{w: 200, h: 100}
	_, tr := layoutVideoTest(t, `<body style="margin:0;height:900px">
        <div style="margin-top:310px;overflow:hidden;width:180px;height:80px;border-radius:12px">
        <video style="display:block;width:200px;height:100px"></video></div></body>`, res)
	before := tr.VideoLayerCandidates(1, 0, 0, 400, 300)[0]
	if before.Visible || before.ScrollClip != image.Rect(0, 310, 180, 390) || before.FixedClip != image.Rect(0, 0, 400, 300) {
		t.Fatalf("unexpected offscreen geometry %+v", before)
	}
	for _, sy := range []int{60, 120, 350} {
		after := tr.VideoLayerCandidates(1, 0, float64(sy), 400, 300)[0]
		if got := before.ScrollClip.Sub(image.Pt(0, sy)).Intersect(before.FixedClip); got != after.Clip {
			t.Errorf("scroll %d: shifted clip %v, fresh clip %v", sy, got, after.Clip)
		}
	}
}
