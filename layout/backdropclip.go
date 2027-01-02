package layout

import (
	"image"
	"math"

	"browser/gfx"
	"browser/internal/geom"
)

type backdropClipKey struct {
	rect  geom.Rect
	radii gfx.CornerRadii
}

// Cache the rounded coverage in device pixels relative to an integer
// origin, so translating a scrolling card does not rasterize it again.
func cachedBackdropClip(c *gfx.Canvas, pc *paintCacheT, r geom.Rect, radii gfx.CornerRadii) bool {
	if pc == nil || c.VectorSink() != nil {
		return false
	}
	m := c.Transform()
	if m.B != 0 || m.C != 0 || !(m.A > 0) || !(m.D > 0) {
		return false
	}
	dr := m.TransformRect(r)
	if !finiteRect(dr) || !finiteIn(dr.Min.X, 1e7) || !finiteIn(dr.Min.Y, 1e7) || !finiteIn(dr.Max.X, 1e7) || !finiteIn(dr.Max.Y, 1e7) {
		return false
	}
	origin := image.Pt(int(math.Floor(dr.Min.X)), int(math.Floor(dr.Min.Y)))
	local := dr.Translate(-float64(origin.X), -float64(origin.Y))
	bounds := image.Rect(0, 0, int(math.Ceil(local.Max.X)), int(math.Ceil(local.Max.Y)))
	area := int64(bounds.Dx()) * int64(bounds.Dy())
	if area <= 0 || area > min(2<<20, int64(docPaintCacheBudget()/8)) {
		return false
	}
	key := backdropClipKey{rect: local}
	for i, p := range radii {
		key.radii[i] = geom.Pt(p.X*m.A, p.Y*m.D)
		if !finiteIn(key.radii[i].X, 1e7) || !finiteIn(key.radii[i].Y, 1e7) {
			return false
		}
	}
	mask, _ := pc.get(key).(*image.Alpha)
	if mask == nil {
		path := gfx.NewPath()
		path.RoundRect(local.Min.X, local.Min.Y, local.W(), local.H(), key.radii)
		mask = gfx.RasterizeMask(path, geom.Identity, gfx.NonZero, bounds)
		pc.put(key, mask, len(mask.Pix))
	}
	return c.ClipMask(mask, origin)
}
