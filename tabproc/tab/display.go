package tab

import (
	"browser/css"
	"browser/engine"
	"browser/tabproc/proto"
)

// The browser's display preferences (proto.Display) for the engine.

func mediaPrefs(d proto.Display) engine.MediaPrefs {
	return engine.MediaPrefs{FontScale: d.FontScale, ReducedMotion: d.ReducedMotion, ReducedTransparency: d.ReducedTransparency,
		ForcedColors: d.ForcedColors, Contrast: d.Contrast, Palette: palette(d.Palette)}
}

func palette(cs []uint32) *css.ForcedPalette {
	if len(cs) != proto.PaletteLen {
		return nil
	}
	var p css.ForcedPalette
	for i, f := range proto.PaletteColors(&p) {
		c := cs[i]
		*f = css.Color{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8), A: uint8(c)}
	}
	return &p
}

// applyDisplay sets d on p (KDisplay).
func applyDisplay(p *engine.Page, d proto.Display) {
	p.SetPrefersDark(d.PrefersDark)
	p.SetForcedDark(d.ForcedDark)
	p.SetSmoothScroll(d.SmoothScroll)
	p.SetMediaPrefs(mediaPrefs(d))
	if d.DisplayScale > 0 {
		p.SetDisplayScale(d.DisplayScale)
	}
}
