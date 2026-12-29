//go:build linux || ios

package android

import (
	"math"
	"strings"
	"testing"

	"browser/platform/osmedia"
)

func TestMediaSessionPayload(t *testing.T) {
	b := mediaSessionPayload(osmedia.Session{Title: strings.Repeat("é", 1000), Artist: "A", State: "playing",
		Actions: []string{"pause", "nexttrack", "seekto"}, HasPosition: true, Duration: 200.5, Position: 50, Rate: 1.5})
	d := newDec(b)
	state, bits, has, dur, pos, rate := d.u32(), d.u32(), d.u32(), d.u32(), d.u32(), d.u32()
	title, artist, album := d.str(4096), d.str(4096), d.str(4096)
	if !d.ok || state != 2 || bits != 1<<1|1<<3|1<<6 || has != 1 || dur != 200500 || pos != 50000 || rate != 1500 {
		t.Errorf("%d %b %d %d %d %d ok=%v", state, bits, has, dur, pos, rate, d.ok)
	}
	if len(title) > maxMediaText || !strings.HasPrefix(title, "éé") || artist != "A" || album != "" {
		t.Errorf("%d %q %q", len(title), artist, album)
	}
	d = newDec(mediaSessionPayload(osmedia.Session{State: "none", Duration: math.NaN(), Rate: math.Inf(1)}))
	if s, _, _, dur, _, rate := d.u32(), d.u32(), d.u32(), d.u32(), d.u32(), d.u32(); s != 0 || dur != 0 || rate != 0 {
		t.Errorf("none: %d %d %d", s, dur, rate)
	}
}

func TestMediaActions(t *testing.T) {
	w := new(Window)
	type call struct {
		a string
		s float64
	}
	var got []call
	w.SetMediaActionHandler(func(a string, s float64) { got = append(got, call{a, s}) })
	for _, p := range [][]byte{nil, new(enc).u32(9).u32(0).b, new(enc).u32(6).u32(math.MaxUint32).b, new(enc).u32(1).b} {
		w.handle(msg{typ: sMediaAction, p: p}) // malformed, unknown, seekto without a time
	}
	w.handle(msg{typ: sMediaAction, p: new(enc).u32(1).u32(math.MaxUint32).b})
	w.handle(msg{typ: sMediaAction, p: new(enc).u32(6).u32(42500).b})
	w.handle(msg{typ: sMediaAction, p: new(enc).u32(100).u32(math.MaxUint32).b})
	if len(got) != 3 || got[0].a != "pause" || !math.IsNaN(got[0].s) || got[1] != (call{"seekto", 42.5}) || got[2].a != "focus" {
		t.Errorf("%v", got)
	}
}
