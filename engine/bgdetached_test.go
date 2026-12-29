package engine

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
	"time"
)

// bgDetachedPage loads body, whose image /i.png the server does not have,
// and returns the page once it has painted without the image. The test
// puts the picture in when it needs it (arriveRed): one that really
// arrives cannot be timed between two frames.
func bgDetachedPage(t *testing.T, body string, mod ...func(*Config)) *testPage {
	t.Helper()
	s := animServer(t, nil, `<!DOCTYPE html><body style="margin:0">`+body)
	tp := newTestPage(t, false, mod...)
	tp.load(s.URL + "/")
	tp.waitFor("image asked for", func(d *Doc) bool {
		for _, e := range d.ds.images {
			if e.bgUse && len(e.bgNodes) > 0 {
				return true
			}
		}
		return false
	})
	tp.idle()
	return tp
}

// arriveRed makes every image of the document a loaded red bitmap.
func arriveRed(ds *docState) {
	im := image.NewRGBA(image.Rect(0, 0, 20, 20))
	draw.Draw(im, im.Rect, image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	for _, e := range ds.images {
		e.state, e.img = imgOK, im
		ds.imageArrived(e)
	}
}

// framePixel returns the pixel at x, y of the frame shown (not of a new
// paint, as Snapshot makes).
func (tp *testPage) framePixel(x, y int) (c color.RGBA) {
	tp.idle()
	tp.do(func(d *Doc) { c = d.ds.p.frame.RGBAAt(x, y) })
	return c
}

// An element with a CSS image is out of the document, hidden or elsewhere
// when the image arrives and back in its place before the next frame: its
// display items are those of the last frame, so only the arrival can ask
// for the repaint.
func TestBackgroundArrivesWhileDetached(t *testing.T) {
	t.Parallel()
	const box = `<div id=d style="background:url(/i.png);width:60px;height:60px"></div>`
	for _, c := range []struct {
		name, html string
		layout     bool   // laid out while the element is out
		away       string // the element's style meanwhile (else it is removed)
	}{
		{"element", box, false, ""},
		{"element, layout between", box, true, ""},
		{"hidden", box, true, "display:none"},
		{"moved", box, true, "background:url(/i.png);width:60px;height:60px;margin-left:300px"},
		{"ancestor", `<section id=d>` + strings.Replace(box, " id=d", "", 1) + `</section>`, false, ""},
		{"generated content", `<style>#d::before{content:url(/i.png);display:block}</style><div id=d></div>`, false, ""},
		{"list marker", `<ul style="margin:0;padding:0;font-size:20px"><li id=d style="list-style:url(/i.png) inside">x</ul>`, false, ""},
		{"img", `<div style="background:url(/i.png);width:1px;height:1px;position:absolute;top:200px"></div><img id=d src="/i.png" style="display:block;width:60px;height:60px">`, false, ""},
		{"in foreignObject", `<svg width=60 height=60 style="display:block"><foreignObject width=60 height=60>` + box + `</foreignObject></svg>`, false, ""},
		{"SVG image", `<svg width=60 height=60 style="display:block"><image id=d href="/i.png" width=60 height=60 /></svg>`, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			tp := bgDetachedPage(t, c.html+`<div style="height:3000px">after</div>`)
			tp.do(func(d *Doc) {
				ds := d.ds
				el := ds.doc.GetElementByID("d")
				par, next := el.Parent, el.NextSibling
				style, _ := el.GetAttribute("style")
				if c.away != "" {
					el.SetAttribute("style", c.away)
				} else {
					el.Remove()
				}
				if c.layout {
					ds.layoutTree()
				}
				arriveRed(ds)
				if c.away != "" {
					el.SetAttribute("style", style)
				} else if err := par.InsertBefore(el, next); err != nil {
					t.Error(err)
				}
				ds.p.dirty = true
			})
			if px := tp.framePixel(10, 10); px != red {
				t.Errorf("pixel %v after the element came back, want red", px)
			}
		})
	}
}

// The same for an animated CSS image: a frame change, or a look at where
// it shows, while the element is out must not end its animation. (Without
// threaded scrolling: the paint of a low-resolution band after each
// layout, lowres.go, finds the element again by itself.)
func TestBackgroundAnimatesAfterDetach(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		out  func(ds *docState, e *imgEntry) // while the element is out
	}{
		{"frame change", func(ds *docState, e *imgEntry) { ds.markAnimDirty(e) }},
		{"near check", func(ds *docState, e *imgEntry) { ds.animNear(e) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := animServer(t, map[string][]byte{"/a.gif": testGIF(t, []color.RGBA{red, green, blue}, 5, 0)},
				`<!DOCTYPE html><body style="margin:0"><div id=d style="background:url(/a.gif);width:60px;height:60px"></div>`)
			tp := newTestPage(t, false, func(c *Config) { c.NoThreadedScroll = true })
			tp.Navigate(s.URL + "/")
			tp.waitFor("animation", func(d *Doc) bool {
				return len(d.ds.anims) == 1 && len(d.ds.anims[0].bgNodes) == 1 && d.ds.p.frame.RGBAAt(10, 10) == green
			})
			tp.do(func(d *Doc) {
				ds := d.ds
				el := ds.doc.GetElementByID("d")
				par, next := el.Parent, el.NextSibling
				el.Remove()
				c.out(ds, ds.anims[0])
				if err := par.InsertBefore(el, next); err != nil {
					t.Error(err)
				}
				ds.p.dirty = true
			})
			seen := map[color.RGBA]bool{}
			tp.waitFor("every frame shown", func(d *Doc) bool {
				seen[d.ds.p.frame.RGBAAt(10, 10)] = true
				return seen[red] && seen[green] && seen[blue]
			})
		})
	}
}

// Elements that stay out are forgotten at the next frame and cost no
// repaint of the page.
func TestBackgroundArrivesForRemoved(t *testing.T) {
	t.Parallel()
	tp := bgDetachedPage(t, `<div id=d style="background:url(/i.png);width:60px;height:60px"></div>`)
	var gen uint64
	tp.do(func(d *Doc) {
		gen = d.ds.loadGen
		d.ds.doc.GetElementByID("d").Remove()
		arriveRed(d.ds)
		d.ds.p.dirty = true
	})
	if px := tp.framePixel(10, 10); px != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("pixel %v where the removed element was, want white", px)
	}
	tp.do(func(d *Doc) {
		if d.ds.loadGen != gen {
			t.Error("the arrival dropped the cached paint")
		}
		if len(d.ds.bgRecheck) != 0 {
			t.Errorf("%d removed elements kept", len(d.ds.bgRecheck))
		}
		for _, e := range d.ds.images {
			if len(e.bgNodes) != 0 {
				t.Errorf("%s: %d users left", e.url, len(e.bgNodes))
			}
		}
	})
}

// An animated CSS image moves to its last frame while its element is
// hidden or elsewhere: no later frame change makes up for a missed
// repaint.
func TestBackgroundLastFrameWhileAway(t *testing.T) {
	t.Parallel()
	const style = "background:url(/a.gif);width:60px;height:60px"
	for _, c := range []struct{ name, away string }{
		{"hidden", "display:none"},
		{"moved", style + ";margin-left:300px"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// ten minutes per frame: only the test moves it
			s := animServer(t, map[string][]byte{"/a.gif": testGIF(t, []color.RGBA{red, green}, 60000, -1)},
				`<!DOCTYPE html><body style="margin:0"><div id=d style="`+style+`"></div>`)
			tp := newTestPage(t, false, func(c *Config) { c.NoThreadedScroll = true })
			tp.load(s.URL + "/")
			tp.waitFor("first frame", func(d *Doc) bool {
				return len(d.ds.anims) == 1 && len(d.ds.anims[0].bgNodes) == 1 && d.ds.p.frame.RGBAAt(10, 10) == red
			})
			tp.idle()
			tp.do(func(d *Doc) {
				ds := d.ds
				e := ds.anims[0]
				el := ds.doc.GetElementByID("d")
				el.SetAttribute("style", c.away)
				ds.layoutTree()
				e.anim.next = time.Now()
				ds.advanceAnimations(time.Now())
				if e.anim.cur != 1 {
					t.Errorf("at frame %d, want 1", e.anim.cur)
				}
				el.SetAttribute("style", style)
				ds.p.dirty = true
			})
			if px := tp.framePixel(10, 10); px != green {
				t.Errorf("pixel %v after the element came back, want the last frame (green)", px)
			}
		})
	}
}

// The same for a fixed element while the page is scrolled away and back,
// which changes nothing in the document.
func TestBackgroundLastFrameWhileScrolled(t *testing.T) {
	t.Parallel()
	s := animServer(t, map[string][]byte{"/a.gif": testGIF(t, []color.RGBA{red, green}, 60000, -1)},
		`<!DOCTYPE html><body style="margin:0"><div id=d style="background:url(/a.gif);width:60px;height:60px;position:fixed"></div><div style="height:9000px">`)
	tp := newTestPage(t, false, func(c *Config) { c.NoThreadedScroll = true })
	tp.load(s.URL + "/")
	tp.waitFor("first frame", func(d *Doc) bool {
		return len(d.ds.anims) == 1 && len(d.ds.anims[0].bgNodes) == 1 && d.ds.p.frame.RGBAAt(10, 10) == red
	})
	tp.idle()
	tp.do(func(d *Doc) {
		ds := d.ds
		ds.scrollTo(0, 5000)
		ds.anims[0].anim.next = time.Now()
		ds.advanceAnimations(time.Now())
		ds.scrollTo(0, 0)
	})
	if px := tp.framePixel(10, 10); px != green {
		t.Errorf("pixel %v after scrolling back, want the last frame (green)", px)
	}
}

// Frame changes of an animation whose place is not known (inside inline
// SVG) repaint the page but keep the pictures made of SVG images and
// other cached paint, also when the page changes all the time.
func TestBackgroundFrameKeepsCaches(t *testing.T) {
	t.Parallel()
	s := animServer(t, map[string][]byte{"/a.gif": testGIF(t, []color.RGBA{red, green}, 60000, 0)},
		`<!DOCTYPE html><body style="margin:0"><svg width=60 height=60 style="display:block"><foreignObject width=60 height=60><div style="background:url(/a.gif);width:60px;height:60px"></div></foreignObject></svg>`)
	tp := newTestPage(t, false, func(c *Config) { c.NoThreadedScroll = true })
	tp.load(s.URL + "/")
	tp.waitFor("first frame", func(d *Doc) bool {
		return len(d.ds.anims) == 1 && len(d.ds.anims[0].bgNodes) == 1 && d.ds.p.frame.RGBAAt(10, 10) == red
	})
	tp.idle()
	var gen uint64
	tp.do(func(d *Doc) {
		ds := d.ds
		gen = ds.loadGen
		if _, ok := ds.bgAnimRect(ds.anims[0]); ok {
			t.Error("the place of the element is known: the test checks nothing")
		}
		ds.anims[0].anim.next = time.Now()
		ds.advanceAnimations(time.Now())
		ds.p.dirty = true
	})
	if px := tp.framePixel(10, 10); px != green {
		t.Errorf("pixel %v after the frame change, want green", px)
	}
	tp.do(func(d *Doc) {
		if d.ds.loadGen != gen {
			t.Error("a frame change dropped the cached paint")
		}
	})
}

// twoFrames loads body with /a.gif, red and then green for good, as a CSS
// image and returns the page at the first frame. Ten minutes per frame:
// only the test moves it (lastFrame).
func twoFrames(t *testing.T, body string, mod ...func(*Config)) *testPage {
	t.Helper()
	s := animServer(t, map[string][]byte{"/a.gif": testGIF(t, []color.RGBA{red, green}, 60000, -1)},
		`<!DOCTYPE html><body style="margin:0">`+body)
	tp := newTestPage(t, false, append(mod, func(c *Config) { c.NoThreadedScroll = true })...)
	tp.load(s.URL + "/")
	tp.waitFor("first frame", func(d *Doc) bool {
		docs := d.ds.p.allDocs()
		ds := docs[len(docs)-1]
		return len(ds.anims) == 1 && len(ds.anims[0].bgNodes) == 1 && d.ds.p.frame.RGBAAt(10, 10) == red
	})
	tp.idle()
	return tp
}

// lastFrame moves the animation of twoFrames to its last frame.
func lastFrame(t *testing.T, ds *docState) {
	t.Helper()
	now := time.Now()
	ds.anims[0].anim.next = now
	ds.advanceAnimations(now)
	if cur := ds.anims[0].anim.cur; cur != 1 {
		t.Errorf("at frame %d, want 1", cur)
	}
}

// The element is hidden or elsewhere because of the viewport's size (a
// media query, or its place in the layout) or a rule edited by script,
// neither of which touches the element.
func TestBackgroundChangesWhileRulesDiffer(t *testing.T) {
	t.Parallel()
	const narrow = "narrow"
	for _, c := range []struct{ name, css, out, back string }{
		{"media query", "@media (max-width:500px) { #d { display:none } }", narrow, ""},
		{"resize", "#d { margin-left:calc(800px - 100vw) }", narrow, ""},
		{"insertRule", "", "s.insertRule('#d { display:none }', 0)", "s.deleteRule(0)"},
		{"rule style", "", "s.cssRules[0].style.marginLeft = '300px'", "s.cssRules[0].style.marginLeft = ''"},
		{"disabled sheet", "", "s.disabled = true", "s.disabled = false"},
	} {
		page := func(img string) string {
			return `<style>#d { width:60px; height:60px; background:url(` + img + `) }` + c.css + `</style><div id=d></div><div style="height:3000px">after</div>`
		}
		scripts := func(cfg *Config) { cfg.ScriptingEnabled = c.out != narrow }
		away := func(ds *docState, change func()) {
			checkAway := func() {
				ds.layoutTree()
				r, ok := ds.tree.BorderBox(ds.doc.GetElementByID("d"))
				if ok && r.Min.X == 0 && r.W() == 60 && r.H() == 60 {
					t.Error("the element is still in its place: the test checks nothing")
				}
			}
			if c.out == narrow {
				w, h := ds.p.devW, ds.p.devH
				ds.p.resize(400, h)
				checkAway()
				change()
				ds.p.resize(w, h)
				return
			}
			run := func(src string) {
				ds.runScript(nil, "{ const s = document.styleSheets[0]; "+src+"; document.body.offsetWidth }", "test", false)
			}
			run(c.out)
			checkAway()
			change()
			run(c.back)
		}
		t.Run(c.name+"/arrives", func(t *testing.T) {
			if c.out != narrow && windowFactory == nil {
				t.Skip("webapi not linked")
			}
			tp := bgDetachedPage(t, page("/i.png"), scripts)
			tp.do(func(d *Doc) { away(d.ds, func() { arriveRed(d.ds) }) })
			if px := tp.framePixel(10, 10); px != red {
				t.Errorf("pixel %v, want red", px)
			}
		})
		t.Run(c.name+"/last frame", func(t *testing.T) {
			if c.out != narrow && windowFactory == nil {
				t.Skip("webapi not linked")
			}
			tp := twoFrames(t, page("/a.gif"), scripts)
			tp.do(func(d *Doc) { away(d.ds, func() { lastFrame(t, d.ds) }) })
			if px := tp.framePixel(10, 10); px != green {
				t.Errorf("pixel %v, want the last frame (green)", px)
			}
		})
	}
}

// The last frame of an animation decoded on demand is ready, or its
// decode ends (animJobDone), while the element is hidden.
func TestBackgroundLastFrameDecodedWhileAway(t *testing.T) {
	setAnimKeep(t, 0)
	for _, late := range []bool{false, true} {
		name := "ready"
		if late {
			name = "late"
		}
		t.Run(name, func(t *testing.T) {
			tp := twoFrames(t, `<div id=d style="background:url(/a.gif);width:60px;height:60px"></div>`)
			tp.waitFor("last frame decoded ahead", func(d *Doc) bool {
				dec := d.ds.anims[0].anim.dec
				dec.mu.Lock()
				defer dec.mu.Unlock()
				return !dec.busy && dec.have == 1
			})
			tp.do(func(d *Doc) {
				ds := d.ds
				if late {
					// due, and a frame painted without it
					lastFrame(t, ds)
					ds.takeAnimDirty()
					ds.bgRecheck = nil
				}
				el := ds.doc.GetElementByID("d")
				el.SetAttribute("hidden", "")
				ds.layoutTree()
				if late {
					ds.animJobDone(ds.anims[0])
				} else {
					lastFrame(t, ds)
				}
				el.RemoveAttribute("hidden")
			})
			if px := tp.framePixel(10, 10); px != green {
				t.Errorf("pixel %v after the element came back, want the last frame (green)", px)
			}
		})
	}
}

// A snapshot between the last frame and the next rendering step paints
// the frame documents too, which must not end their second look.
func TestBackgroundLastFrameThenSnapshot(t *testing.T) {
	t.Parallel()
	const box = `<div id=d style="background:url(/a.gif);width:60px;height:60px;position:fixed;top:0;left:0"></div><div style="height:9000px"></div>`
	for _, c := range []struct {
		name  string
		frame bool // in an <iframe>
		out   func(ds *docState)
		back  func(ds *docState)
	}{
		{"page, hidden", false, hideD, showD},
		{"page, scrolled", false, scrollOut, scrollBack},
		{"frame, hidden", true, hideD, showD},
		{"frame, scrolled", true, scrollOut, scrollBack},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			html := box
			if c.frame {
				html = `<iframe style="border:0;display:block;width:300px;height:200px" srcdoc="` +
					strings.ReplaceAll(`<body style="margin:0">`+box, `"`, "&quot;") + `"></iframe>`
			}
			tp := twoFrames(t, html)
			tp.do(func(d *Doc) {
				docs := d.ds.p.allDocs()
				ds := docs[len(docs)-1]
				if (ds != d.ds) != c.frame {
					t.Error("the animation is in another document")
					return
				}
				c.out(ds)
				ds.layoutTree()
				lastFrame(t, ds)
				c.back(ds)
				if px := d.ds.p.snapshot(false).RGBAAt(10, 10); px != green {
					t.Errorf("snapshot: pixel %v, want green", px)
				}
			})
			if px := tp.framePixel(10, 10); px != green {
				t.Errorf("pixel %v after the snapshot, want the last frame (green)", px)
			}
		})
	}
}

func hideD(ds *docState)      { ds.doc.GetElementByID("d").SetAttribute("hidden", "") }
func showD(ds *docState)      { ds.doc.GetElementByID("d").RemoveAttribute("hidden") }
func scrollOut(ds *docState)  { ds.scrollTo(0, 5000) }
func scrollBack(ds *docState) { ds.scrollTo(0, 0) }
