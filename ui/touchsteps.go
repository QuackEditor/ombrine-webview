package ui

import "math"

// touchScrollSteps batches small movements into three-line jumps when enabled.
// The remainder follows a drag into its fling, and is discarded when that
// gesture ends: separate swipes never inherit movement from each other.
// A zero step preserves ordinary continuous touch scrolling.
type touchScrollSteps struct {
	step float64 // device pixels
	x, y float64
}

func (s *touchScrollSteps) add(dx, dy float64) (float64, float64) {
	if !(s.step > 0) {
		return dx, dy
	}
	s.x += dx
	s.y += dy
	x := math.Trunc(s.x/s.step) * s.step
	y := math.Trunc(s.y/s.step) * s.step
	s.x -= x
	s.y -= y
	return x, y
}
