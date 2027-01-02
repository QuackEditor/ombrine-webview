package layout

import (
	"math"

	"browser/css"
	"browser/dom"
	"browser/gfx"
	"browser/internal/geom"
	"browser/layout/fc"
)

// Custom scrollbars (::-webkit-scrollbar; css/webkitscrollbar.go), as
// Chromium draws them (CustomScrollbar, CustomScrollbarTheme): a scroll
// container that a ::-webkit-scrollbar rule matches, and whose
// scrollbar-width and scrollbar-color are auto, reserves gutters as wide
// as its ::-webkit-scrollbar style's width (vertical bar) and height
// (horizontal bar), auto meaning the default thickness, display: none
// none; the bars paint the bar, track, thumb and corner styles like
// boxes (background, border, border-radius), nothing for a part without
// a style (no arrow buttons, no default track or thumb). With overlay or
// hidden scrollbars (ScrollbarSize 0: the oracle's and WPT's
// Chromium --hide-scrollbars equivalent, text modes) custom scrollbars
// take no space either; an axis they do not hide gets the default
// overlay bar. The viewport takes the root element's
// ::-webkit-scrollbar style, else the body's (Blink).

// maxCustomScrollbar bounds a custom scrollbar's thickness (CSS px).
const maxCustomScrollbar = 512.0

// sbParts are the custom scrollbar styles of a scroll container, read
// when the display list is built (customParts).
type sbParts struct {
	bar, thumb, track, corner *css.ComputedStyle
	// v, h: the vertical bar's width and the horizontal bar's height the
	// bar style asks for (auto: the classic default)
	v, h float64
}

// customBarStyle returns the ::-webkit-scrollbar style of element n
// (style cs) when its scrollbars are custom, else nil.
func (t *Tree) customBarStyle(n *dom.Node, cs *css.ComputedStyle) *css.ComputedStyle {
	if t == nil || t.r == nil || n == nil || cs == nil || n.Type != dom.ElementNode {
		return nil
	}
	if cs.ScrollbarWidth != css.ScrollbarWidthAuto || cs.ScrollbarColor.Set {
		return nil // standard scrollbars (Chromium 121+)
	}
	return t.r.PseudoBox(n, css.PseudoScrollbar)
}

// customThickness returns the vertical bar width and the horizontal bar
// height of the ::-webkit-scrollbar style ps; def is the thickness for
// auto.
func customThickness(ps *css.ComputedStyle, def float64) (v, h float64) {
	if ps.Display.IsNone() {
		return 0, 0
	}
	return partThickness(ps.Width, ps.MinWidth, ps.MaxWidth, def), partThickness(ps.Height, ps.MinHeight, ps.MaxHeight, def)
}

// partThickness resolves a scrollbar dimension with its min/max
// (percentages resolve against 0, as in Chromium).
func partThickness(l, mn, mx css.Length, def float64) float64 {
	v := def
	if !l.IsAuto() {
		v = fc.LengthOr(l, 0, def)
	}
	if x, ok := fc.Length(mx, 0); ok && v > x {
		v = x
	}
	if x, ok := fc.Length(mn, 0); ok && v < x {
		v = x
	}
	if !(v > 0) {
		return 0
	}
	return math.Min(v, maxCustomScrollbar)
}

// gutterSizes returns the vertical scrollbar width and the horizontal
// scrollbar height that scroll container b reserves when its overflow
// shows those scrollbars.
func (t *Tree) gutterSizes(b *Box) (v, h float64) {
	cs := b.Style
	if b.pseudo == css.PseudoNone {
		if ps := t.customBarStyle(b.Node, cs); ps != nil {
			if t.sbSize <= 0 {
				return 0, 0
			}
			return customThickness(ps, t.sbSize)
		}
	}
	s := t.scrollbarSize(cs)
	return s, s
}

// viewportBarStyle returns the ::-webkit-scrollbar style of the viewport's
// scrollbars and the element it comes from (the root element, else the
// body), nil when they are standard.
func (t *Tree) viewportBarStyle() (*css.ComputedStyle, *dom.Node) {
	root := t.Root
	if root == nil || root.Node == nil || root.Style == nil || t.r == nil {
		return nil, nil
	}
	if ps := t.customBarStyle(root.Node, root.Style); ps != nil {
		return ps, root.Node
	}
	if cs := root.Style; cs.ScrollbarWidth != css.ScrollbarWidthAuto || cs.ScrollbarColor.Set || t.doc == nil {
		return nil, nil
	}
	if body := t.doc.Body(); body != nil {
		if ps := t.r.PseudoBox(body, css.PseudoScrollbar); ps != nil {
			return ps, body
		}
	}
	return nil, nil
}

// partsOf reads the part styles of element n whose ::-webkit-scrollbar
// style is bar; old is returned when nothing changed.
func (t *Tree) partsOf(n *dom.Node, bar *css.ComputedStyle, old *sbParts) *sbParts {
	sp := sbParts{bar: bar,
		thumb:  t.r.PseudoBox(n, css.PseudoScrollbarThumb),
		track:  t.r.PseudoBox(n, css.PseudoScrollbarTrack),
		corner: t.r.PseudoBox(n, css.PseudoScrollbarCorner)}
	def := t.sbSize
	if def <= 0 {
		def = classicScrollbarSize
	}
	sp.v, sp.h = customThickness(bar, def)
	if old != nil && *old == sp {
		return old
	}
	return &sp
}

// customParts returns the custom scrollbar styles of scroll container b
// (nil: standard scrollbars).
func (t *Tree) customParts(b *Box) *sbParts {
	if b.Node == nil || b.pseudo != css.PseudoNone {
		return nil
	}
	ps := t.customBarStyle(b.Node, b.Style)
	if ps == nil {
		return nil
	}
	return t.partsOf(b.Node, ps, b.customSB())
}

// customSB returns the custom scrollbar styles of scroll container b
// (customParts, recorded when the display list is built; nil: standard).
func (b *Box) customSB() *sbParts {
	if b.rare == nil {
		return nil
	}
	return b.rare.sbp
}

func (b *Box) setCustomSB(sp *sbParts) {
	if b.rare == nil && sp == nil {
		return
	}
	b.rareData().sbp = sp
}

// hiddenCustomSB reports whether b has custom scrollbars that hide both
// bars.
func hiddenCustomSB(b *Box) bool {
	sp := b.customSB()
	return sp != nil && sp.v <= 0 && sp.h <= 0
}

// viewportParts returns the custom scrollbar styles of the viewport (nil:
// standard scrollbars).
func (t *Tree) viewportParts() *sbParts {
	ps, n := t.viewportBarStyle()
	if ps == nil {
		return nil
	}
	return t.partsOf(n, ps, t.vsbp)
}

// hashParts adds the custom scrollbar styles sp to a display item hash.
func (t *Tree) hashParts(h *hasher, sp *sbParts) {
	if sp == nil {
		return
	}
	h.wb(7)
	for _, ps := range [...]*css.ComputedStyle{sp.bar, sp.thumb, sp.track, sp.corner} {
		if ps == nil {
			h.wb(0)
			continue
		}
		h.wb(1)
		h.wu(t.styleHash(ps))
	}
}

// paintCustomScrollbars paints the custom scrollbars sp of scroll
// container b (padding box pad, client size cw×ch, scroll size sw×sh).
func (p *painter) paintCustomScrollbars(b *Box, sp *sbParts, pad geom.Rect, cw, ch, sw, sh float64) {
	cs := b.Style
	if b.sbW() > 0 || b.sbH() > 0 {
		vw, hh := b.sbW(), b.sbH()
		if vw > 0 {
			bar := geom.Rect{Min: geom.Pt(pad.Max.X-vw, pad.Min.Y), Max: geom.Pt(pad.Max.X, pad.Max.Y-hh)}
			p.customBar(b, sp, bar, true, ch, sh, b.scrollY())
		}
		if hh > 0 {
			bar := geom.Rect{Min: geom.Pt(pad.Min.X, pad.Max.Y-hh), Max: geom.Pt(pad.Max.X-vw, pad.Max.Y)}
			p.customBar(b, sp, bar, false, cw, sw, b.scrollX())
		}
		if vw > 0 && hh > 0 {
			corner := geom.Rect{Min: geom.Pt(pad.Max.X-vw, pad.Max.Y-hh), Max: pad.Max}
			p.c.Save()
			p.c.ClipRect(corner)
			p.paintPart(b, sp.corner, corner)
			p.c.Restore()
		}
		return
	}
	// no gutters: overlay scrollbars for the axes the styles do not hide
	showY := sp.v > 0 && (cs.OverflowY == css.OverflowScroll || cs.OverflowY == css.OverflowAuto && sh > ch+0.5)
	showX := sp.h > 0 && (cs.OverflowX == css.OverflowScroll || cs.OverflowX == css.OverflowAuto && sw > cw+0.5)
	if showX || showY {
		p.drawBars(p.t.sb(cs), pad, sw, sh, b.scrollX(), b.scrollY(), showX, showY, nil)
	}
}

// customBar paints one custom scrollbar in bar: the bar style, the track
// (inset by its margins along the bar) and the thumb, whose length is
// the visible fraction of the track, at least the thumb's min-height
// (min-width), and which goes away when it does not fit (Chromium
// ScrollbarTheme::ThumbLength).
func (p *painter) customBar(b *Box, sp *sbParts, bar geom.Rect, vertical bool, client, total, pos float64) {
	if bar.Empty() {
		return
	}
	p.c.Save()
	defer p.c.Restore()
	p.c.ClipRect(bar)
	p.paintPart(b, sp.bar, bar)
	track := customTrack(sp, bar, vertical)
	if ts := sp.track; ts != nil {
		if track.Empty() {
			return
		}
		p.paintPart(b, ts, track)
	}
	if r, ok := customThumb(sp, track, vertical, client, total, pos); ok {
		p.paintPart(b, sp.thumb, r)
	}
}

// customTrack returns the track rectangle of a custom scrollbar in bar
// (the track style's margins along the bar taken off).
func customTrack(sp *sbParts, bar geom.Rect, vertical bool) geom.Rect {
	track := bar
	if ts := sp.track; ts != nil {
		if vertical {
			track.Min.Y += math.Max(0, fc.LengthOr(ts.MarginTop, bar.H(), 0))
			track.Max.Y -= math.Max(0, fc.LengthOr(ts.MarginBottom, bar.H(), 0))
		} else {
			track.Min.X += math.Max(0, fc.LengthOr(ts.MarginLeft, bar.W(), 0))
			track.Max.X -= math.Max(0, fc.LengthOr(ts.MarginRight, bar.W(), 0))
		}
	}
	return track
}

// customThumb returns the thumb rectangle of a custom scrollbar with
// track track at scroll position pos (ok false: no thumb).
func customThumb(sp *sbParts, track geom.Rect, vertical bool, client, total, pos float64) (geom.Rect, bool) {
	th := sp.thumb
	if th == nil || track.Empty() || !(total > client+0.5) || !(client > 0) {
		return geom.Rect{}, false // nothing to scroll: no thumb
	}
	length := track.H()
	minLen := fc.LengthOr(th.MinHeight, 0, 0)
	if !vertical {
		length = track.W()
		minLen = fc.LengthOr(th.MinWidth, 0, 0)
	}
	tl := math.Max(math.Round(length*client/total), minLen)
	if !(tl <= length) || !(tl > 0) {
		return geom.Rect{}, false
	}
	off := CustomThumbOffset(length, tl, total-client, pos)
	if vertical {
		return geom.RectXYWH(track.Min.X, track.Min.Y+off, track.W(), tl), true
	}
	return geom.RectXYWH(track.Min.X+off, track.Min.Y, tl, track.H()), true
}

// CustomThumbOffset is the offset along its track of a custom scrollbar
// thumb of length tl in a track of length length, for scroll position pos
// of scroll range mx (CSS px, whole numbers as Chromium rounds them).
func CustomThumbOffset(length, tl, mx, pos float64) float64 {
	if !(mx > 0) {
		return 0
	}
	return math.Round((length - tl) * math.Max(0, math.Min(1, pos/mx)))
}

// ViewportCustomVBar is the viewport's custom vertical scrollbar
// (::-webkit-scrollbar in a gutter) as an embedder that moves its thumb
// itself (the compositor) models it: the thumb is ThumbLen long at
// offset CustomThumbOffset(Track.H(), ThumbLen, Range, scrollY) from the
// top of Track; everything else in Bar does not depend on the offset.
type ViewportCustomVBar struct {
	Bar, Track geom.Rect // viewport coordinates
	ThumbLen   float64   // 0: no thumb
	Range      float64   // vertical scroll range
}

// CustomVBar returns the viewport's custom vertical scrollbar (ok false:
// the viewport has no custom scrollbar in a gutter). Valid after the
// display list is built.
func (t *Tree) CustomVBar() (ViewportCustomVBar, bool) {
	if t == nil || t.Root == nil || t.vsbp == nil || t.vsb <= 0 {
		return ViewportCustomVBar{}, false
	}
	cs := t.Root.Style
	if cs == nil || cs.ScrollbarWidth == css.ScrollbarWidthNone || t.vp.NoScrollbars {
		return ViewportCustomVBar{}, false
	}
	sp := t.vsbp
	for _, ps := range [...]*css.ComputedStyle{sp.bar, sp.track, sp.thumb} {
		if styleHasFixedBackground(ps) {
			// (painted for the scroll offset: not a sprite)
			return ViewportCustomVBar{}, false
		}
	}
	if sp.thumb != nil {
		for _, sh := range sp.thumb.BoxShadow {
			if !sh.Inset && !sh.Color.IsTransparent() {
				// (painted outside the thumb: clipped off at one end of
				// the track, shown when it moves)
				return ViewportCustomVBar{}, false
			}
		}
	}
	_, cvh := t.clientVP()
	bar := geom.Rect{Min: geom.Pt(t.vp.W-t.vsb, 0), Max: geom.Pt(t.vp.W, t.vp.H)}
	v := ViewportCustomVBar{Bar: bar, Track: customTrack(sp, bar, true), Range: math.Max(0, t.docH-cvh)}
	if r, ok := customThumb(sp, v.Track, true, cvh, t.docH, 0); ok {
		v.ThumbLen = r.H()
	}
	return v, true
}

// PaintCustomVBar paints the viewport's custom vertical scrollbar (see
// CustomVBar) in viewport coordinates: without its thumb (thumb false),
// or its thumb alone where it is for the root scroll offset sy (thumb
// true). Nothing is painted when the viewport has no custom scrollbar.
func (t *Tree) PaintCustomVBar(c *gfx.Canvas, thumb bool, sy float64) {
	v, ok := t.CustomVBar()
	if !ok || c == nil {
		return
	}
	sp := t.vsbp
	p := &painter{c: c, t: t}
	c.Save()
	defer c.Restore()
	c.ClipRect(v.Bar)
	if thumb {
		if v.ThumbLen > 0 {
			off := CustomThumbOffset(v.Track.H(), v.ThumbLen, v.Range, sy)
			p.paintPart(t.Root, sp.thumb, geom.RectXYWH(v.Track.Min.X, v.Track.Min.Y+off, v.Track.W(), v.ThumbLen))
		}
		return
	}
	p.paintPart(t.Root, sp.bar, v.Bar)
	if sp.track != nil && !v.Track.Empty() {
		p.paintPart(t.Root, sp.track, v.Track)
	}
}

// paintPart paints a scrollbar or slider part styled ps in r.
// The originating box b provides background images.
func (p *painter) paintPart(b *Box, ps *css.ComputedStyle, r geom.Rect) {
	if ps == nil || r.Empty() || ps.Visibility != css.VisibilityVisible || ps.Display.IsNone() {
		return
	}
	g := makeGeom(ps, r, fc.Border(ps), fc.Edges{})
	p.paintOuterShadows(ps, g)
	p.paintBackground(b, ps, g, g, nil)
	p.paintInsetShadows(ps, g)
	p.paintBorder(ps, g)
}

// sbPal returns the scrollbar palette of a scroll container styled cs:
// its color scheme's, with scrollbar-color applied.
func (t *Tree) sbPal(cs *css.ComputedStyle) *sbColors {
	pal := t.sb(cs)
	sc := cs.ScrollbarColor
	if !sc.Set {
		return pal
	}
	thumb, track := sc.Thumb, sc.Track
	if thumb.Current {
		thumb = cs.Color
	}
	if track.Current {
		track = cs.Color
	}
	c := *pal
	c.thumb, c.arrow, c.overlayThumb = thumb, thumb, thumb
	c.track, c.corner, c.overlayTrack = track, track, track
	return &c
}
