package layout

import (
	"image"
	"image/color"
	"math/rand"
	"testing"
	"weak"

	"browser/css"
	"browser/gfx"
	"browser/html"
	"browser/internal/geom"
)

func TestBackdropClipMaskPixels(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	pc := &paintCacheT{}
	for i := 0; i < 150; i++ {
		r := geom.RectXYWH(rng.Float64()*40+1000, rng.Float64()*40+2000, rng.Float64()*120+60, rng.Float64()*80+40)
		scale := []float64{1, 1.25, 1.3333333333333, 2, 2.625}[i%5]
		m := geom.Translate(-r.Min.X*scale+19.3, -r.Min.Y*scale+17.1).Mul(geom.Scale(scale, scale*1.1))
		m.F -= r.Min.Y * scale * .1
		radii := gfx.CornerRadii{{X: 13.3, Y: 17.1}, {X: 9.7, Y: 13.1}, {X: 19.1, Y: 5.7}, {X: 7.3, Y: 9.1}}
		var images [2]*image.RGBA
		for kind := range images {
			img := image.NewRGBA(image.Rect(0, 0, 500, 400))
			images[kind] = img
			c := gfx.NewCanvas(img)
			c.SetTransform(m)
			if kind == 0 {
				p := gfx.NewPath()
				p.RoundRect(r.Min.X, r.Min.Y, r.W(), r.H(), radii)
				c.ClipPath(p, gfx.NonZero)
			} else if !cachedBackdropClip(c, pc, r, radii) {
				t.Fatal("cache refused")
			}
			c.SetTransform(geom.Identity)
			c.FillRect(geom.RectXYWH(0, 0, 500, 400), color.NRGBA{255, 0, 0, 255})
		}
		for k, v := range images[0].Pix {
			if v != images[1].Pix[k] {
				t.Fatalf("case %d scale %g byte %d: %d != %d", i, scale, k, v, images[1].Pix[k])
			}
		}
	}
}

func TestBackdropClipReuse(t *testing.T) {
	defer func() { useFilterCache = true }()
	for _, scale := range []float64{1, 1.25, 2} {
		doc := html.ParseString("<!doctype html>", html.ParseOptions{})
		budget := &mockPaintBudget{cap: 4 << 20}
		BindPaintBudget(doc, budget)
		pc := paintCacheOf(doc)
		b := &Backdrop{box: geom.RectXYWH(19.25, 37.5, 122.5, 87.25), radii: gfx.UniformRadii(13.25), opacity: 1,
			filters: []css.FilterFunc{{Kind: css.FilterBlur, Amount: 12}}, cache: weak.Make(pc)}
		count := func() int {
			pc.mu.Lock()
			defer pc.mu.Unlock()
			n := 0
			for k := range pc.m {
				if _, ok := k.(backdropClipKey); ok {
					n++
				}
			}
			return n
		}
		for i, dy := range []float64{0, -17, -43, 29} {
			b.m = geom.Translate(0, dy).Mul(geom.Scale(scale, scale))
			b.clips = []clipStep{{m: b.m, rect: geom.RectXYWH(5.5, 21.5, 165.25, 125.5), radii: gfx.UniformRadii(17.25)}}
			for _, alpha := range []float64{1, .65} {
				b.opacity = alpha
				var images [2]*image.RGBA
				for kind := range images {
					img := image.NewRGBA(image.Rect(0, 0, 400, 320))
					images[kind] = img
					for y := 0; y < 320; y++ {
						for x := 0; x < 400; x++ {
							img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x + y), 255})
						}
					}
					c := gfx.NewCanvas(img)
					c.ClipRect(geom.RectXYWH(8.25, 11.75, 330.5, 270.25))
					useFilterCache = kind == 1
					ApplyBackdrop(c, b)
					if c.Transform() != geom.Identity || c.GlobalAlpha() != 1 {
						t.Fatal("ApplyBackdrop leaked canvas state")
					}
				}
				for k, v := range images[0].Pix {
					if v != images[1].Pix[k] {
						t.Fatalf("scale %g dy %g alpha %g byte %d: %d != %d", scale, dy, alpha, k, v, images[1].Pix[k])
					}
				}
			}
			if n := count(); n != 2 {
				t.Fatalf("scale %g translation %d: %d masks, want 2 reused across translations", scale, i, n)
			}
		}
		used := budget.used.Load()
		if used <= 0 {
			t.Fatal("cache was not charged to paint budget")
		}
		if freed := TrimPaintCache(doc, -1); freed != used || budget.used.Load() != 0 {
			t.Fatalf("budget release: used %d freed %d left %d", used, freed, budget.used.Load())
		}
		UnbindPaintBudget(doc)
	}
}
