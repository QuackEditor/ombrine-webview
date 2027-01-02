package layout

import (
	"image"
	"testing"

	"browser/gfx"
	"browser/internal/geom"
)

func TestBackdropBlurDamageGrid(t *testing.T) {
	defer func() { useFilterCache = true }()
	bg := reset + `<style>html{background:white}#bg{position:absolute;left:0;top:0;width:400px;height:240px;background:repeating-linear-gradient(37deg,#e23 0 7px,#28e 7px 15px)}</style><div id=bg></div>`
	for _, filters := range []string{"blur(12px)", "blur(24px)", "contrast(1.7) blur(12px)", "hue-rotate(35deg) blur(12px) brightness(.8) blur(24px)"} {
		p := layoutHTML(t, bg+`<div style="position:absolute;left:0;top:0;width:400px;height:200px;border-radius:12px;opacity:.8;backdrop-filter:`+filters+`"></div>`, 400, 240)
		useFilterCache = false
		full := paintWith(t, p, 400, 240, geom.Identity, geom.Rect{})
		for _, damage := range []image.Rectangle{image.Rect(39, 31, 173, 169), image.Rect(0, 0, 85, 71), image.Rect(315, 133, 400, 200)} {
			for _, cached := range []bool{false, true} {
				useFilterCache = cached
				part := paintWith(t, layoutHTML(t, bg, 400, 240), 400, 240, geom.Identity, geom.Rect{})
				c := gfx.NewCanvas(part)
				c.ClipRect(geom.Rect{Min: geom.Pt(float64(damage.Min.X), float64(damage.Min.Y)), Max: geom.Pt(float64(damage.Max.X), float64(damage.Max.Y))})
				p.tr.Paint(c, geom.RectXYWH(0, 0, 400, 240))
				if md, n := diffRect(full, part, damage, 0); n > 0 {
					t.Errorf("%s damage %v cache %v: %d pixels differ, max %d", filters, damage, cached, n, md)
				}
			}
		}
	}
}
