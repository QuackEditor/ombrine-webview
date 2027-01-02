package gfx

import "image"

// ClipMask intersects the clip with immutable device-space alpha coverage,
// translated by offset. It returns false for a vector canvas or nil mask.
// The mask pixels must remain unchanged while any canvas or recording uses
// this clip. Clipping is independent of the current transform.
func (c *Canvas) ClipMask(mask *image.Alpha, offset image.Point) bool {
	if mask == nil || c.vec != nil {
		return false
	}
	old := c.st.clip
	shifted := &clipRegion{r: mask.Rect.Add(offset), mask: mask.Pix, stride: mask.Stride}
	box := c.clipBox().Intersect(shifted.r)
	res := emptyClip
	if !box.Empty() {
		res = shifted.crop(box)
		if old.masked() {
			pix := make([]uint8, box.Dx()*box.Dy())
			for y := box.Min.Y; y < box.Max.Y; y++ {
				if c.shouldStop(box.Dx()) {
					c.st.clip = emptyClip
					c.recClip()
					return true
				}
				a, b := res.row(y, box.Min.X, box.Dx()), old.row(y, box.Min.X, box.Dx())
				out := pix[(y-box.Min.Y)*box.Dx():]
				for x, v := range a {
					out[x] = mul255(uint32(v), uint32(b[x]))
				}
			}
			res = &clipRegion{r: box, mask: pix, stride: box.Dx()}
		}
	}
	c.st.clip = res
	c.recClip()
	return true
}
