package proto

import (
	"math"

	"browser/css"
	"browser/tabproc/wire"
)

// Display is the browser's display and accessibility preferences for a
// tab's pages (engine.Config's PrefersDark, ForcedDark, MediaPrefs,
// DisplayScale and the smooth scrolling preference): in Init, then in
// KDisplay when one changes.
type Display struct {
	PrefersDark, ForcedDark bool
	SmoothScroll            bool
	DisplayScale            float64 // the screen's scale (0: the DPR)
	// MediaPrefs
	FontScale                          float64 // 0: default
	ReducedMotion, ReducedTransparency bool
	ForcedColors                       bool
	Contrast                           string // "", "more", "less", "custom"
	// Palette: the forced colors palette as RGBA, PaletteLen colors in
	// css.ForcedPalette's field order; nil for the default.
	Palette []uint32
}

// PaletteLen is the number of colors of css.ForcedPalette.
const PaletteLen = 19

func (d Display) encode(w *wire.Writer) {
	w.Bool(d.PrefersDark)
	w.Bool(d.ForcedDark)
	w.Bool(d.SmoothScroll)
	w.F64(d.DisplayScale)
	w.F64(d.FontScale)
	w.Bool(d.ReducedMotion)
	w.Bool(d.ReducedTransparency)
	w.Bool(d.ForcedColors)
	w.Str(clip(d.Contrast, 16))
	if len(d.Palette) == PaletteLen {
		w.U8(PaletteLen)
		for _, c := range d.Palette {
			w.U32(c)
		}
	} else {
		w.U8(0)
	}
}

func decodeDisplay(r *wire.Reader) (Display, bool) {
	d := Display{PrefersDark: r.Bool(), ForcedDark: r.Bool(), SmoothScroll: r.Bool(), DisplayScale: r.F64(), FontScale: r.F64(),
		ReducedMotion: r.Bool(), ReducedTransparency: r.Bool(), ForcedColors: r.Bool(), Contrast: r.Str(16)}
	switch n := r.U8(); n {
	case 0:
	case PaletteLen:
		d.Palette = make([]uint32, PaletteLen)
		for i := range d.Palette {
			d.Palette[i] = r.U32()
		}
	default:
		return Display{}, false
	}
	okScale := func(v, lo, hi float64) bool { return v == 0 || !math.IsNaN(v) && v >= lo && v <= hi }
	switch d.Contrast {
	case "", "more", "less", "custom":
	default:
		return Display{}, false
	}
	return d, okScale(d.DisplayScale, 0.25, 8) && okScale(d.FontScale, 0.5, 4)
}

// Encode encodes a KDisplay message.
func (d Display) Encode() []byte {
	var w wire.Writer
	d.encode(&w)
	return w.Out()
}

// DecodeDisplay decodes a KDisplay message.
func DecodeDisplay(b []byte) (Display, error) {
	r := wire.NewReader(b)
	d, ok := decodeDisplay(r)
	if !ok || r.Done() != nil {
		return Display{}, ErrBad
	}
	return d, nil
}

// PaletteColors lists p's colors in Display.Palette's order.
func PaletteColors(p *css.ForcedPalette) []*css.Color {
	return []*css.Color{&p.Canvas, &p.CanvasText, &p.LinkText, &p.VisitedText, &p.ActiveText,
		&p.ButtonFace, &p.ButtonText, &p.ButtonBorder, &p.Field, &p.FieldText, &p.Highlight, &p.HighlightText,
		&p.SelectedItem, &p.SelectedItemText, &p.Mark, &p.MarkText, &p.GrayText, &p.AccentColor, &p.AccentColorText}
}

// EncodePalette is p for Display.Palette (nil for nil).
func EncodePalette(p *css.ForcedPalette) []uint32 {
	if p == nil {
		return nil
	}
	c := *p
	out := make([]uint32, 0, PaletteLen)
	for _, f := range PaletteColors(&c) {
		out = append(out, uint32(f.R)<<24|uint32(f.G)<<16|uint32(f.B)<<8|uint32(f.A))
	}
	return out
}
