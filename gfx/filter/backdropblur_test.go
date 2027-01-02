package filter

import (
	"image"
	"testing"
)

func TestBackdropBlurAppearance(t *testing.T) {
	src := blurTestImage(301, 399)
	for _, sigma := range []float64{6, 8, 10, 12, 16, 24, 31} {
		got := BackdropBlur(src, src.Rect, sigma)
		want := GaussianBlur(src, src.Rect, sigma, sigma, EdgeDuplicate)
		worst := 0
		for i, v := range got.Pix {
			d := int(v) - int(want.Pix[i])
			worst = max(worst, d, -d)
			if i%4 == 3 && (got.Pix[i-1] > v || got.Pix[i-2] > v || got.Pix[i-3] > v) {
				t.Fatalf("sigma %g: non-premultiplied pixel %d", sigma, i/4)
			}
		}
		// Backdrops allow a coarser approximation than ordinary filters.
		// This hard-edged test image bounds that intentional tradeoff;
		// GaussianBlur's existing tighter comparisons remain separate.
		t.Logf("sigma %g: worst channel difference %d", sigma, worst)
		if worst > 16 {
			t.Errorf("sigma %g: channel difference %d exceeds 16", sigma, worst)
		}
		for _, r := range []image.Rectangle{image.Rect(37, 29, 173, 181), image.Rect(0, 0, 43, 61), image.Rect(267, 341, 301, 399)} {
			part := BackdropBlur(src, r, sigma)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if part.RGBAAt(x, y) != got.RGBAAt(x, y) {
						t.Fatalf("sigma %g: partial blur differs at %d,%d", sigma, x, y)
					}
				}
			}
		}
	}
}

func TestBackdropBlurFallback(t *testing.T) {
	src := blurTestImage(91, 87)
	for _, sigma := range []float64{0, 1.5, 5.9, 32, 60} {
		got := BackdropBlur(src, src.Rect, sigma)
		want := GaussianBlur(src, src.Rect, sigma, sigma, EdgeDuplicate)
		for i, v := range got.Pix {
			if v != want.Pix[i] {
				t.Fatalf("sigma %g: fallback differs at byte %d", sigma, i)
			}
		}
	}
}
