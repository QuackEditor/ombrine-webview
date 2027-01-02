package gfx

import (
	"image"
	"image/color"
	"testing"

	"browser/internal/geom"
)

func TestClipMaskMatchesPath(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 2} {
		for _, fraction := range []float64{0, 0.125, 0.3, 0.75} {
			path := NewPath()
			path.RoundRect(fraction, fraction, 83.5, 91.25, UniformRadii(13.25))
			m := geom.Scale(scale, scale)
			mask := RasterizeMask(path, m, NonZero, image.Rect(-1, -1, 180, 200))
			for _, offset := range []image.Point{{0, 0}, {9, 7}, {-21, -14}, {51, 80}} {
				for _, nested := range []bool{false, true} {
					for _, parallel := range []bool{false, true} {
						var images [2]*image.RGBA
						for kind := range images {
							img := image.NewRGBA(image.Rect(0, 0, 180, 200))
							images[kind] = img
							c := NewCanvas(img)
							if parallel {
								c.BeginParallel(4)
							}
							c.ClipRect(geom.RectXYWH(11, 7, 130, 165))
							if nested {
								p := NewPath()
								p.RoundRect(8.3, 13.7, 140, 159, UniformRadii(22))
								c.ClipPath(p, NonZero)
							}
							if kind == 0 {
								c.SetTransform(geom.Translate(float64(offset.X), float64(offset.Y)).Mul(m))
								c.ClipPath(path, NonZero)
							} else if !c.ClipMask(mask, offset) {
								t.Fatal("mask refused")
							}
							c.SetTransform(geom.Identity)
							c.FillRect(geom.RectXYWH(0, 0, 180, 200), color.NRGBA{170, 20, 90, 183})
							c.Flush()
						}
						for i, v := range images[0].Pix {
							if v != images[1].Pix[i] {
								t.Fatalf("scale %g fraction %g offset %v nested %v parallel %v byte %d: %d != %d", scale, fraction, offset, nested, parallel, i, v, images[1].Pix[i])
							}
						}
					}
				}
			}
		}
	}
}

func TestClipMaskInterrupt(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 500, 500))
	c := NewCanvas(img)
	p := NewPath()
	p.RoundRect(0, 0, 500, 500, UniformRadii(25))
	c.ClipPath(p, NonZero)
	c.Save()
	mask := image.NewAlpha(img.Rect)
	for i := range mask.Pix {
		mask.Pix[i] = 128
	}
	c.SetInterrupt(func() bool { return true })
	c.ClipMask(mask, image.Point{})
	if !c.stopping || !c.ClipBounds().Empty() {
		t.Fatal("interrupted mask intersection did not leave an empty clip")
	}
	c.Restore()
	c.SetInterrupt(nil)
	c.FillRect(geom.RectXYWH(0, 0, 500, 500), color.NRGBA{B: 255, A: 255})
	if got := img.RGBAAt(250, 250); got != (color.RGBA{B: 255, A: 255}) {
		t.Fatalf("restored clip did not paint normally: %v", got)
	}
	if got := img.RGBAAt(0, 0); got != (color.RGBA{}) {
		t.Fatalf("restored clip lost its rounded corner: %v", got)
	}
}
