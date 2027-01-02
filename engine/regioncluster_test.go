package engine

import (
	"image"
	"testing"
)

// Far-apart dirty regions are painted in separate passes, close ones in
// one (regionClusters).
func TestRegionClusters(t *testing.T) {
	b := &tileBand{img: image.NewRGBA(image.Rect(0, 0, 1280, tileBandDev))}
	job := func(i, x0, y0, x1, y1 int) bandRegion {
		return bandRegion{i: i, b: b, r: image.Rect(x0, y0, x1, y1)}
	}
	// four 40 px dots spread over four bands, two of them side by side
	jobs := []bandRegion{job(0, 860, 220, 900, 256), job(1, 860, 0, 900, 10), job(1, 240, 100, 280, 140), job(1, 290, 100, 330, 140), job(4, 80, 130, 120, 170)}
	cs := regionClusters(jobs)
	if len(cs) != 3 {
		t.Fatalf("%d clusters, want 3: %v", len(cs), cs)
	}
	n := 0
	for _, c := range cs {
		n += len(c)
		for k := 1; k < len(c); k++ {
			if c[k].i < c[k-1].i {
				t.Errorf("cluster not in band order: %v", c)
			}
		}
	}
	if n != len(jobs) {
		t.Errorf("%d regions in clusters, want %d", n, len(jobs))
	}
	// a full-width band repaint and its neighbour: one pass
	if cs := regionClusters([]bandRegion{job(2, 0, 0, 1280, 256), job(3, 0, 0, 1280, 100)}); len(cs) != 1 {
		t.Errorf("adjacent large regions split into %d clusters", len(cs))
	}
}
