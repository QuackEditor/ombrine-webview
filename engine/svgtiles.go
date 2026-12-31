package engine

import (
	"browser/css"
	"browser/dom"
)

// An image that arrives for an <image> element of an inline <svg> changes
// pixels that no display item describes. Dropping the whole tile cache for
// it leaves the compositor without bands while the page is being scrolled
// (a feed with SVG avatars), so where the place is certain the bands stay:
// an <svg> with an <image> has no state signature (layout.VolatileRect.Sig
// is 0), and paintTiled repaints its rectangle on every content change
// (imageArrived moves ds.resGen). The other caches still see
// ds.loadGen. When in doubt inlineSVGImage says no, and everything is
// painted again as for other arrivals.

// inlineSVGImage reports whether e is shown only by <image> elements that
// paint inside the rectangle of their own inline <svg>, and nowhere else.
func (ds *docState) inlineSVGImage(e *imgEntry) bool {
	if e.svg != nil || len(e.bgNodes) == 0 {
		return false // (no nodes: too many to track, or not known)
	}
	for n := range e.bgNodes {
		if n.Namespace != dom.NamespaceSVG || n.LocalName != "image" || !ds.svgImageInPlace(n) {
			return false
		}
	}
	return true
}

// svgImageInPlace is inlineSVGImage for one <image> element n.
func (ds *docState) svgImageInPlace(n *dom.Node) bool {
	inSVG := true
	for a, d := n, 0; a != nil; a, d = a.FlatTreeParent(), d+1 {
		if d > 1024 {
			return false
		}
		if a.Type != dom.ElementNode {
			return a.Type == dom.DocumentNode && !inSVG
		}
		if a.Namespace == dom.NamespaceSVG {
			switch a.LocalName {
			case "image", "g", "svg":
			default:
				// <symbol>, <defs>, <clipPath>, <mask>, <pattern>,
				// <marker>, <filter>: painted where they are referenced;
				// <foreignObject>
				return false
			}
			if a.HasAttr("id") {
				return false // <use> or <feImage> may show it elsewhere
			}
		} else {
			inSVG = false
		}
		cs := ds.res.Style(a)
		if cs == nil || paintsElsewhere(cs) || cs.ClipPath.Kind == css.ShapeURL && a != n {
			// (a clip path on the image itself only takes pixels away)
			return false
		}
		if a.LocalName == "svg" && inSVG && (cs.OverflowX == css.OverflowVisible || cs.OverflowY == css.OverflowVisible) {
			return false // (layout clips every inline <svg> today; don't rely on it)
		}
	}
	return false
}

// paintsElsewhere reports styles that may put an element's pixels outside
// its rectangle in the document, or in another layer.
func paintsElsewhere(cs *css.ComputedStyle) bool {
	return cs.Position == css.PositionFixed || cs.Position == css.PositionSticky ||
		len(cs.Filter) > 0 || len(cs.BackdropFilter) > 0 || cs.MaskLayers() != nil ||
		len(cs.EffectiveTransform()) > 0
}
