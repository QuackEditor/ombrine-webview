package svg

import (
	"math"

	"browser/css"
	"browser/dom"
	"browser/internal/geom"
	"browser/resource"
	"browser/style"
)

// Repaint bounds of SMIL animations (engine/smil.go markSMILDirty): an
// inline <svg> whose animations only change simple shapes need not be
// repainted whole every frame, only where those shapes paint now and
// painted in the previous frame.

// maxAnimatedBoundsTargets bounds the animated elements AnimatedBounds
// measures (more: the caller repaints the whole root).
const maxAnimatedBoundsTargets = 64

// maxAnimatedBoundsAncestors bounds the ancestors AnimatedBounds checks
// between a target and the root.
const maxAnimatedBoundsAncestors = 256

// AnimationTargets returns the elements whose attributes or properties
// the SMIL timeline attached to rs animates at its last Update, and ok
// false when there are more than maxAnimatedBoundsTargets of them.
func AnimationTargets(rs *style.Resolver) (targets []*dom.Node, ok bool) {
	s := snapshotFor(rs, nil)
	if s == nil {
		return nil, true
	}
	seen := map[*dom.Node]bool{}
	for _, m := range [...]map[*dom.Node]map[string][]layer{s.attrs, s.props} {
		for n, names := range m {
			if len(names) == 0 || seen[n] {
				continue
			}
			if len(targets) >= maxAnimatedBoundsTargets {
				return nil, false
			}
			seen[n] = true
			targets = append(targets, n)
		}
	}
	return targets, true
}

// Animated reports whether the SMIL timeline attached to rs animates an
// attribute or property of n.
func Animated(rs *style.Resolver, n *dom.Node) bool {
	s := snapshotFor(rs, nil)
	return s != nil && (len(s.attrs[n]) > 0 || len(s.props[n]) > 0)
}

// AnimatedBounds returns rectangles, in the canvas space in which the
// outermost <svg> element root occupies viewport (as Render takes it),
// that cover what the elements of root animated by the SMIL timeline
// attached to rs paint with their current animated values, strokes
// included. ok is false when they cannot be bounded that way: an
// animated element that is not a basic shape or path, that is inside
// definitions (gradients, patterns, markers, masks, clip paths, symbols),
// that may be referenced (it or an ancestor has an id), that has markers
// or a non-scaling stroke, in a root with a filter, under a group
// transformed, clipped or masked relative to its bounding box, or whose
// animated attributes change what it references or how it is styled
// (class, style, href).
// Animated elements outside root are left out (see AnimationTargets).
func AnimatedBounds(root *dom.Node, rs *style.Resolver, res resource.Provider, viewport geom.Rect) (rects []geom.Rect, ok bool) {
	if root == nil || rs == nil || root.Type != dom.ElementNode || root.Namespace != dom.NamespaceSVG || viewport.Empty() {
		return nil, false
	}
	s := snapshotFor(rs, res)
	if s == nil {
		return nil, true
	}
	targets, ok := AnimationTargets(rs)
	if !ok {
		return nil, false
	}
	rd := newRenderer(root, rs, res)
	if cs := rd.st.styleOf(root); cs == nil || len(cs.Filter) > 0 {
		return nil, false
	}
	// a filter anywhere in the root may read what is painted before it
	// (BackgroundImage: a displaced copy of an animated shape)
	count := 0
	for n := root.FirstChild; n != nil; {
		if count++; count > maxAnimatedBoundsScan {
			return nil, false
		}
		if n.Type == dom.ElementNode {
			if cs := rd.st.styleOf(n); cs != nil && len(cs.Filter) > 0 {
				return nil, false
			}
		}
		if n.FirstChild != nil {
			n = n.FirstChild
			continue
		}
		for n != root && n.NextSibling == nil {
			n = n.Parent
		}
		if n == root {
			break
		}
		n = n.NextSibling
	}
	for _, n := range targets {
		if n == nil || !root.Contains(n) {
			continue
		}
		if n == root || !boundableTarget(n, root) {
			return nil, false
		}
		for _, m := range [...]map[*dom.Node]map[string][]layer{s.attrs, s.props} {
			for name := range m[n] {
				switch name {
				case "class", "style", "id", "href", "xlink:href", "filter", "marker", "marker-start", "marker-mid", "marker-end", "vector-effect", "display", "visibility":
					return nil, false
				}
			}
		}
		for a := n; a != nil && a != root; a = a.Parent {
			if a.Type != dom.ElementNode {
				continue
			}
			cs := rd.st.styleOf(a)
			if cs == nil || len(cs.Filter) > 0 {
				return nil, false
			}
			if a != n && (cs.TransformBox != css.TransformBoxViewBox || cs.ClipPath.Kind != css.ShapeNone || cs.MaskLayers() != nil) {
				// a group transformed, clipped or masked relative to its
				// bounding box: the target's geometry moves its siblings
				return nil, false
			}
		}
		cs := rd.st.styleOf(n)
		if cs == nil || cs.MarkerStart != "" || cs.MarkerMid != "" || cs.MarkerEnd != "" || cs.VectorEffect != css.VectorEffectNone {
			return nil, false
		}
		cx, _, screen := rd.walkCTM(n, viewport)
		b, ok := rd.bboxContent(cx, n, cs, bboxFill)
		if !ok || !finiteRect(b) || b.W() < 0 || b.H() < 0 {
			return nil, false // (no geometry, or over the render budget)
		}
		if b.Empty() && cs.Stroke.Kind == css.PaintNone {
			continue // (nothing painted; a horizontal line's stroke paints)
		}
		if cs.Stroke.Kind != css.PaintNone {
			// (bboxStroke caps miters: the stroker does not)
			w := rd.strokeWidth(cx, cs) / 2
			switch {
			case cs.StrokeLinejoin == css.StrokeLinejoinMiter || cs.StrokeLinejoin == css.StrokeLinejoinMiterClip ||
				cs.StrokeLinejoin == css.StrokeLinejoinArcs:
				w *= math.Max(cs.StrokeMiterlimit, math.Sqrt2)
			case cs.StrokeLinecap == css.StrokeLinecapSquare:
				w *= math.Sqrt2
			}
			if !(w >= 0) || w > 1e6 {
				return nil, false
			}
			b = b.Inset(-w, -w, -w, -w)
		}
		r := screen.TransformRect(b)
		if !finiteRect(r) {
			return nil, false
		}
		// anti-aliasing reaches a pixel beyond the geometry
		rects = append(rects, r.Inset(-2, -2, -2, -2))
	}
	return rects, true
}

// boundableTarget reports whether animated element n (inside root) is a
// basic shape or path painted in place: not inside definitions, and
// neither it nor an ancestor below root can be referenced by id.
func boundableTarget(n, root *dom.Node) bool {
	if n.Namespace != dom.NamespaceSVG {
		return false
	}
	switch n.LocalName {
	case "rect", "circle", "ellipse", "line", "polyline", "polygon", "path":
	default:
		return false
	}
	depth := 0
	for a := n; a != nil && a != root; a = a.Parent {
		if depth++; depth > maxAnimatedBoundsAncestors {
			return false
		}
		if a.Type != dom.ElementNode {
			continue
		}
		if a.Namespace != dom.NamespaceSVG || a.GetAttr("id") != "" {
			return false
		}
		switch a.LocalName {
		case "defs", "symbol", "marker", "pattern", "clipPath", "mask", "linearGradient", "radialGradient",
			"filter", "switch", "foreignObject", "svg", "use", "a":
			return false
		}
	}
	return true
}

// maxAnimatedBoundsScan bounds the nodes of a root AnimatedBounds looks
// at for filters (a larger root is repainted whole).
const maxAnimatedBoundsScan = 8192

func finiteRect(r geom.Rect) bool {
	for _, v := range [...]float64{r.Min.X, r.Min.Y, r.Max.X, r.Max.Y} {
		if v != v || v > 1e15 || v < -1e15 {
			return false
		}
	}
	return true
}
