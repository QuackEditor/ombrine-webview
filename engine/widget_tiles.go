package engine

import (
	"context"
	"image"
	"strconv"
	"sync/atomic"

	"browser/dom"
	"browser/internal/geom"
	"browser/internal/widgetid"
	"browser/layout"
	"browser/platform"
)

// WidgetTileRunner runs on a separate goroutine until canceled. The tile
// receives only its own events and returns pixels, never DOM or markup. A nil frame
// requests a fresh process for a changed app.
type WidgetTileRunner func(context.Context, widgetid.ID, int, int, <-chan platform.Event, func(*image.RGBA))

type widgetTile struct {
	id      widgetid.ID
	w, h    int
	img     *image.RGBA
	cancel  context.CancelFunc
	input   chan platform.Event
	pressed bool
}

func (ds *docState) bindWidgetTiles() {
	ds.doc.Node.Descendants(func(n *dom.Node) bool {
		if !n.IsHTMLElement("canvas") {
			return true
		}
		id, ok := widgetid.Parse(n.GetAttr("data-widget"))
		w, _ := strconv.Atoi(n.GetAttr("width"))
		h, _ := strconv.Atoi(n.GetAttr("height"))
		if ok && (w == 280 || w == 576) && (h == 240 || h == 480) {
			if ds.widgetTiles == nil {
				ds.widgetTiles = make(map[*dom.Node]*widgetTile)
			}
			ds.widgetTiles[n] = &widgetTile{id: id, w: w, h: h}
		}
		return len(ds.widgetTiles) < ntpTiles
	})
}

func (t *widgetTile) stop() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
		t.input = nil
		t.pressed = false
	}
}
func (ds *docState) stopWidgetTiles() {
	ds.activeTile = nil
	for _, t := range ds.widgetTiles {
		t.stop()
	}
}

func (ds *docState) syncWidgetTiles(tree *layout.Tree) {
	p := ds.p
	vp := geom.RectXYWH(ds.scrollX, ds.scrollY, float64(p.devW)/p.dpr, float64(p.devH)/p.dpr)
	for n, t := range ds.widgetTiles {
		b, ok := tree.BorderBox(n)
		if p.hidden || !ok || b.Intersect(vp).Empty() {
			if ds.activeTile == n {
				ds.activeTile = nil
			}
			t.stop()
			continue
		}
		if t.cancel != nil {
			continue
		}
		ctx, cancel := context.WithCancel(ds.ctx)
		in := make(chan platform.Event, 64)
		t.cancel, t.input = cancel, in
		var latest atomic.Pointer[image.RGBA]
		gen := ds.gen
		frame := func(src *image.RGBA) {
			if src == nil {
				p.postGen("rendering", gen, func() {
					if !ds.unloaded && t.input == in {
						t.stop()
						t.img = nil
						if ds.activeTile == n {
							ds.activeTile = nil
						}
						p.dirty = true
					}
				})
				return
			}
			if ctx.Err() != nil || src.Rect != image.Rect(0, 0, t.w, t.h) {
				return
			}
			// The producer reuses its frame memory immediately after the callback.
			img := image.NewRGBA(src.Rect)
			for y := 0; y < t.h; y++ {
				copy(img.Pix[y*img.Stride:(y+1)*img.Stride], src.Pix[y*src.Stride:])
			}
			if latest.Swap(img) != nil {
				return
			}
			if !p.postGen("rendering", gen, func() {
				img := latest.Swap(nil)
				if !ds.unloaded && t.input == in {
					t.img = img
					p.dirty = true
				}
			}) {
				latest.Store(nil)
			}
		}
		go func() {
			p.cfg.RunWidgetTile(ctx, t.id, t.w, t.h, in, frame)
			if ctx.Err() == nil {
				p.postGen("rendering", gen, func() {
					if !ds.unloaded && t.input == in {
						t.stop()
						if ds.activeTile == n {
							ds.activeTile = nil
						}
						delete(ds.widgetTiles, n)
						n.SetAttribute("style", "display:none")
						p.dirty = true
					}
				})
			}
		}()
	}
}

// Finish a drag without sharing coordinates outside the tile or clicking
// a control along its edge.
func (ds *docState) releaseWidgetPointer() bool {
	if t := ds.widgetTiles[ds.activeTile]; t != nil && t.pressed {
		t.pressed = false
		return t.send(platform.MouseEvent{Kind: platform.MouseUp, Button: platform.ButtonLeft, X: -1, Y: -1})
	}
	return false
}

// A click grants focus to exactly one tile. Tab and Escape give it back
// to the browser. Never send a page coordinate or another field's keys.
func (ds *docState) widgetInput(ev platform.Event) bool {
	var x, y int
	switch e := ev.(type) {
	case platform.FocusEvent:
		if !e.Focused {
			ds.releaseWidgetPointer()
			ds.activeTile = nil
		}
		return false
	case platform.KeyEvent:
		if e.Key == "Tab" || e.Key == "Escape" {
			ds.releaseWidgetPointer()
			ds.activeTile = nil
			return false
		}
		if ds.activeTile == nil || ds.doc.Focused() != ds.activeTile {
			return false
		}
		return ds.widgetTiles[ds.activeTile].send(e)
	case platform.MouseEvent:
		if e.Kind == platform.MouseDown {
			ds.releaseWidgetPointer()
			ds.activeTile = nil
		} else if ds.activeTile == nil {
			return false
		}
		x, y = e.X, e.Y
	case platform.WheelEvent:
		if ds.activeTile == nil || e.Mods.Ctrl() {
			return false
		}
		x, y = e.X, e.Y
	default:
		return false
	}
	n, pt := ds.hit(float64(x)/ds.p.dpr, float64(y)/ds.p.dpr)
	if e, ok := ev.(platform.MouseEvent); ok && e.Kind == platform.MouseUp && e.Button == platform.ButtonLeft && n != ds.activeTile {
		return ds.releaseWidgetPointer()
	}
	t := ds.widgetTiles[n]
	if t == nil || t.input == nil || t.img == nil {
		return false
	}
	b, ok := ds.tree.BorderBox(n)
	if !ok || b.Empty() {
		return false
	}
	x, y = int(pt.X*float64(t.w)/b.W()), int(pt.Y*float64(t.h)/b.H())
	if x < 0 || x >= t.w || y < 0 || y >= t.h {
		return false
	}
	switch e := ev.(type) {
	case platform.MouseEvent:
		if e.Kind == platform.MouseDown && e.Button == platform.ButtonLeft {
			ds.focus(n, false)
			ds.activeTile = n
			t.pressed = true
		} else if e.Kind == platform.MouseUp && e.Button == platform.ButtonLeft {
			t.pressed = false
		}
		if n != ds.activeTile {
			return false
		}
		e.X, e.Y, e.DX, e.DY, e.Serial = x, y, 0, 0, 0
		return t.send(e)
	case platform.WheelEvent:
		if n != ds.activeTile {
			return false
		}
		e.X, e.Y = x, y
		return t.send(e)
	}
	return false
}
func (t *widgetTile) send(ev platform.Event) bool {
	if t.input == nil {
		return false
	}
	select {
	case t.input <- ev:
	default:
	}
	return true
}
