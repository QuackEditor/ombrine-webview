package tab

import (
	"reflect"
	"testing"

	"browser/css"
	"browser/tabproc/proto"
)

// The palette order covers every color of css.ForcedPalette, once.
func TestPaletteFields(t *testing.T) {
	var p css.ForcedPalette
	fs := proto.PaletteColors(&p)
	if n := reflect.TypeOf(p).NumField(); len(fs) != n || n != proto.PaletteLen {
		t.Fatalf("%d fields listed, %d in css.ForcedPalette, PaletteLen %d", len(fs), n, proto.PaletteLen)
	}
	seen := map[*css.Color]bool{}
	for _, f := range fs {
		if seen[f] {
			t.Fatal("a color listed twice")
		}
		seen[f] = true
	}
	cs := make([]uint32, proto.PaletteLen)
	cs[proto.PaletteLen-1] = 0x11223344
	if got := palette(cs); got.AccentColorText != (css.Color{R: 0x11, G: 0x22, B: 0x33, A: 0x44}) {
		t.Fatalf("last color %+v", got.AccentColorText)
	}
}
