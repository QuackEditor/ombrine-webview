package filter

import (
	"image"
	"math"
)

// BackdropBlur is a lower-cost Gaussian approximation for translucent
// backdrop effects. Medium deviations use a source-aligned reduced image
// and retain three running-box passes, accepting small sampling differences.
// Ordinary GaussianBlur and its accuracy guarantees are unchanged.
func BackdropBlur(src *image.RGBA, r image.Rectangle, sigma float64) *image.RGBA {
	if sigma >= 6 && sigma < 32 && src != nil && !src.Rect.Empty() {
		p := makePlan(sigma)
		f := backdropFactor(sigma)
		q := backdropPlan(p, f)
		if out := blurAtScale(src, r, p, p, q, q, f, f, EdgeDuplicate, true); out != nil {
			return out
		}
	}
	return GaussianBlur(src, r, sigma, sigma, EdgeDuplicate)
}

func backdropFactor(sigma float64) int {
	if sigma >= 12 {
		return 4
	}
	return 2
}

// BackdropBlurInputRect is the input region required for BackdropBlur.
// It includes the reduced kernel's support and interpolation taps. Aligning
// its origin to the source keeps preceding stages on the same sampling grid
// in partial-damage and full-frame paints.
func BackdropBlurInputRect(out, bound image.Rectangle, sigma float64) image.Rectangle {
	p := makePlan(sigma)
	if sigma >= 6 && sigma < 32 {
		f := backdropFactor(sigma)
		return backdropInput(out, bound, p, backdropPlan(p, f), f)
	}
	return out.Inset(-p.margin).Intersect(bound)
}

func backdropInput(out, bound image.Rectangle, p, q blurPlan, f int) image.Rectangle {
	margin := max(p.margin, f*(q.margin+2))
	if out.Min.X < math.MinInt+margin || out.Min.Y < math.MinInt+margin || out.Max.X > math.MaxInt-margin || out.Max.Y > math.MaxInt-margin {
		return bound
	}
	s := out.Inset(-margin).Intersect(bound)
	if s.Empty() {
		return s
	}
	s.Min.X = bound.Min.X + (s.Min.X-bound.Min.X)/f*f
	s.Min.Y = bound.Min.Y + (s.Min.Y-bound.Min.Y)/f*f
	s.Max.X = min(bound.Max.X, bound.Min.X+(s.Max.X-bound.Min.X+f-1)/f*f)
	s.Max.Y = min(bound.Max.Y, bound.Min.Y+(s.Max.Y-bound.Min.Y+f-1)/f*f)
	return s
}

// Match the variance of the full-resolution box plan after accounting for
// block averaging and bilinear reconstruction. Nearby odd box widths keep
// all three passes symmetric and retain the linear-time running sums.
func backdropPlan(p blurPlan, f int) blurPlan {
	if f == 1 {
		return p
	}
	variance := 0.0
	for _, b := range p.boxes {
		d := float64(b[1] - b[0] + 1)
		variance += (d*d - 1) / 12
	}
	variance = (variance - float64(f*f-1)/4) / float64(f*f)
	width := int(math.Floor(math.Sqrt(4*variance + 1)))
	if width%2 == 0 {
		width--
	}
	width = max(1, width)
	lo := float64(width*width-1) / 12
	hi := float64((width+2)*(width+2)-1) / 12
	wider := max(0, min(3, int(math.Round((variance-3*lo)/(hi-lo)))))
	boxes := make([][2]int, 3)
	margin := 0
	for i := range boxes {
		d := width
		if i < wider {
			d += 2
		}
		h := d / 2
		boxes[i] = [2]int{-h, h}
		margin += h
	}
	return blurPlan{boxes: boxes, margin: margin}
}
