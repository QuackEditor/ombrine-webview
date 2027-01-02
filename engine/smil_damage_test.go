package engine

import (
	"image"
	"strings"
	"testing"
	"time"
)

// SMIL animations of simple shapes in a large inline SVG repaint only
// where the shapes paint (markSMILDirty, svg.AnimatedBounds), and the
// frames built that way match a full repaint, including shapes that
// start being animated later and shapes with an animation that ends.
func TestSMILShapeDamage(t *testing.T) {
	var path strings.Builder
	path.WriteString("M0,200")
	for x := 0; x <= 800; x += 4 {
		y := 200 + (x*37)%120 - 60
		path.WriteString(" L" + itoa(x) + "," + itoa(y))
	}
	page := `<!doctype html><body style="margin:0;background:#123"><div style="height:2000px">
<svg width="800" height="400" viewBox="0 0 800 400" style="display:block;background:radial-gradient(#345,#012)">
<path d="` + path.String() + `" fill="none" stroke="#e44" stroke-width="3"/>
<g><circle cx="700" cy="100" r="3.5" fill="#2c5"><animate attributeName="r" values="3.5;9.5;3.5" dur="0.6s" repeatCount="indefinite"/>
<animate attributeName="opacity" values="0.8;0.2;0.8" dur="0.6s" repeatCount="indefinite"/></circle></g>
<rect y="50" width="10" height="10" fill="#f0f"><animate attributeName="x" from="0" to="700" dur="2s" fill="freeze"/></rect>
<circle cx="100" cy="300" r="10" fill="#fd0" stroke="#000" stroke-width="4"><set attributeName="cx" to="300" begin="0.5s" fill="freeze"/></circle>
<rect x="400" y="300" width="20" height="20" fill="#0af"><animate attributeName="x" from="400" to="500" begin="0.2s" dur="0.4s" fill="remove"/></rect>
</svg></div></body>`
	fl := &frameLog{keep: true}
	base := smilServer(t, map[string]string{"/": page})
	tp := newTestPage(t, false, func(c *Config) { c.OnFrame = fl.onFrame })
	tp.load(base + "/")
	// let the animations run (the set begins, the rect's animation ends)
	t0 := time.Now()
	tp.waitFor("animations", func(*Doc) bool { return time.Since(t0) > 1200*time.Millisecond })
	var small, sig bool
	tp.do(func(d *Doc) {
		ds := d.ds
		if ds.tree != nil {
			for _, v := range ds.tree.VolatileItems() {
				if v.Rect.W() >= 800 && v.Sig != 0 {
					sig = true
				}
			}
		}
		if tl := ds.smil.tl; tl != nil {
			tl.Pause(ds.smilClock())
		}
		for _, dm := range ds.smil.prevDamage {
			small = len(dm.rects) > 0
			for _, r := range dm.rects {
				if r.W() > 60 || r.H() > 60 {
					small = false
				}
			}
		}
	})
	if !small {
		t.Error("the animated shapes were not bounded (whole-root repaints)")
	}
	if !sig {
		t.Error("the animated svg is volatile content of unknown state (signature 0)")
	}
	// the frames stop changing once paused: the last one came through
	// the damage path
	time.Sleep(100 * time.Millisecond)
	tp.idle()
	fl.mu.Lock()
	n := len(fl.frames)
	var last *image.RGBA
	if n > 0 {
		last = fl.frames[n-1].img
	}
	fl.mu.Unlock()
	if last == nil {
		t.Fatal("no frame")
	}
	img, err := tp.Snapshot(false)
	if err != nil {
		t.Fatal(err)
	}
	if n, at := countDiff(last, img, 2); n > 0 {
		t.Errorf("last frame differs from a full repaint in %d pixels (first at %v: %v vs %v)", n, at, last.RGBAAt(at.X, at.Y), img.RGBAAt(at.X, at.Y))
	}
}

// An element animated in one <svg> and drawn by a <use> in another: the
// second root's pixels change too (layout's svgSig gives it 0).
func TestSMILDamageUseAcrossRoots(t *testing.T) {
	smilMatchesRepaint(t, `<!doctype html><body style="margin:0;background:#123">
<svg width="200" height="100" style="display:block"><circle id="dot" cx="20" cy="50" r="10" fill="#f0f"/>
<animate href="#dot" attributeName="cx" from="20" to="180" dur="2s" fill="freeze"/></svg>
<svg width="200" height="100" style="display:block"><use href="#dot"/></svg></body>`)
}

// The same when the animation ends (fill remove): the other root's
// signature is no longer 0, and its copy must go back.
func TestSMILDamageUseAcrossRootsEnd(t *testing.T) {
	smilMatchesRepaint(t, `<!doctype html><body style="margin:0;background:#123">
<svg width="200" height="100" style="display:block"><circle id="dot" cx="20" cy="50" r="10" fill="#f0f"/>
<animate href="#dot" attributeName="cx" from="20" to="180" dur="0.4s"/></svg>
<svg width="200" height="100" style="display:block"><use href="#dot"/></svg></body>`)
}

// The same with more animated elements than AnimatedBounds measures.
func TestSMILDamageUseAcrossRootsMany(t *testing.T) {
	var many strings.Builder
	for i := 0; i < 70; i++ {
		many.WriteString(`<rect x="` + itoa(i*2) + `" y="90" width="2" height="2" fill="#0f0"><animate attributeName="y" values="90;95" dur="1s" repeatCount="indefinite"/></rect>`)
	}
	smilMatchesRepaint(t, `<!doctype html><body style="margin:0;background:#123">
<svg width="200" height="100" style="display:block"><circle id="dot" cx="20" cy="50" r="10" fill="#f0f"/>`+many.String()+`
<animate href="#dot" attributeName="cx" from="20" to="180" dur="2s" fill="freeze"/></svg>
<svg width="200" height="100" style="display:block"><use href="#dot"/></svg></body>`)
}

// More animations than AnimatedBounds measures, moving a shape in
// another SVG that has no animation elements of its own.
func TestSMILDamageManyTargetsOtherRoot(t *testing.T) {
	var anims strings.Builder
	for i := 0; i < 70; i++ {
		anims.WriteString(`<animate href="#d` + itoa(i) + `" attributeName="cx" from="` + itoa(10+i*2) + `" to="` + itoa(150+i) + `" dur="2s" fill="freeze"/>`)
	}
	var dots strings.Builder
	for i := 0; i < 70; i++ {
		dots.WriteString(`<circle id="d` + itoa(i) + `" cx="` + itoa(10+i*2) + `" cy="50" r="4" fill="#f0f"/>`)
	}
	smilMatchesRepaint(t, `<!doctype html><body style="margin:0;background:#123">
<svg width="200" height="100" style="display:block">`+anims.String()+`</svg>
<svg width="300" height="100" style="display:block">`+dots.String()+`</svg></body>`)
}

// A shape moving in an SVG under a CSS blur: the blur's halo around the
// old position goes too (the damage meets an isolated filter group).
func TestSMILDamageUnderBlur(t *testing.T) {
	smilMatchesRepaint(t, `<!doctype html><body style="margin:0;background:#123">
<div style="filter:blur(4px);padding:20px"><svg width="300" height="100" style="display:block">
<rect y="40" width="20" height="20" fill="#f0f"><animate attributeName="x" from="0" to="280" dur="2s" fill="freeze"/></rect></svg></div></body>`)
}

// smilMatchesRepaint runs page's animations for 0.8 s, pauses them and
// compares the last frame with a full repaint.
func smilMatchesRepaint(t *testing.T, page string) {
	t.Helper()
	fl := &frameLog{keep: true}
	base := smilServer(t, map[string]string{"/": page})
	tp := newTestPage(t, false, func(c *Config) { c.OnFrame = fl.onFrame })
	tp.load(base + "/")
	t0 := time.Now()
	tp.waitFor("animations", func(*Doc) bool { return time.Since(t0) > 800*time.Millisecond })
	tp.do(func(d *Doc) {
		if tl := d.ds.smil.tl; tl != nil {
			tl.Pause(d.ds.smilClock())
		}
	})
	time.Sleep(100 * time.Millisecond)
	tp.idle()
	fl.mu.Lock()
	var last *image.RGBA
	if n := len(fl.frames); n > 0 {
		last = fl.frames[n-1].img
	}
	fl.mu.Unlock()
	if last == nil {
		t.Fatal("no frame")
	}
	img, err := tp.Snapshot(false)
	if err != nil {
		t.Fatal(err)
	}
	if n, at := countDiff(last, img, 2); n > 0 {
		t.Errorf("last frame differs from a full repaint in %d pixels (first at %v: %v vs %v)", n, at, last.RGBAAt(at.X, at.Y), img.RGBAAt(at.X, at.Y))
	}
}
