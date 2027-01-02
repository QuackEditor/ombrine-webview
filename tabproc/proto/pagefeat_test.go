package proto

import (
	"math"
	"strings"
	"testing"
)

func TestFeatureStateBounds(t *testing.T) {
	good := State{ReaderActive: true, ReaderAvailable: true, PDF: true, PDFZoom: 1.25, PreviewW: 300, PreviewH: 500, TouchPan: true, LayoutPending: true}
	got, seq, e := DecodeState(EncodeState(good, 7))
	if e != nil || got != good || seq != 7 {
		t.Fatal(got, seq, e)
	}
	for _, z := range []float64{-1, 101, math.NaN(), math.Inf(1)} {
		bad := good
		bad.PDFZoom = z
		if _, _, e := DecodeState(EncodeState(bad, 7)); e == nil {
			t.Fatal("invalid PDF zoom accepted", z)
		}
	}
	bad := good
	bad.PreviewW = 16385
	if _, _, e := DecodeState(EncodeState(bad, 7)); e == nil {
		t.Fatal("large preview")
	}
	var q SpellQuery
	if DecodeFeature([]byte(strings.Repeat(" ", MaxFeatureBytes+1)), &q) == nil {
		t.Fatal("large feature")
	}
}
