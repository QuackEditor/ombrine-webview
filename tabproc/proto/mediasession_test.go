package proto

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestMediaSessionCodec(t *testing.T) {
	s := MediaSession{Title: "T", Artist: "A", Album: "L", State: "playing", Actions: []string{"play", "pause", "seekto"},
		Duration: 100, Position: 5, Rate: 1, HasPosition: true}
	got, err := DecodeMediaSession(s.Encode())
	if err != nil || got.Title != "T" || got.State != "playing" || !slices.Equal(got.Actions, s.Actions) || got.Position != 5 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []MediaSession{
		{State: "playing", HasPosition: true, Duration: math.NaN()},
		{State: "playing", HasPosition: true, Duration: 10, Position: 11},
		{State: "playing", HasPosition: true, Duration: 10, Rate: 100},
		{Title: "\xff", State: "paused"},
	} {
		if _, err := DecodeMediaSession(bad.Encode()); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	// out of range without a position: dropped, not refused
	if got, err := DecodeMediaSession(MediaSession{State: "paused", Duration: -1}.Encode()); err != nil || got.Duration != 0 {
		t.Errorf("%+v %v", got, err)
	}
	a, err := DecodeMediaAction(MediaAction{Action: 6, Seek: 3}.Encode())
	if err != nil || a.Action != 6 || a.Seek != 3 {
		t.Errorf("%+v %v", a, err)
	}
	for _, bad := range []MediaAction{{Action: 9}, {Seek: -1}, {Seek: math.Inf(1)}} {
		if _, err := DecodeMediaAction(bad.Encode()); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func FuzzDecodeMediaSession(f *testing.F) {
	f.Add(MediaSession{Title: "T", State: "paused"}.Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		if s, err := DecodeMediaSession(b); err == nil {
			if _, err := DecodeMediaSession(s.Encode()); err != nil {
				t.Fatalf("%+v", s)
			}
		}
	})
}

// Whatever the page reported, Fit gives a session the browser accepts.
func TestMediaSessionFit(t *testing.T) {
	for _, s := range []MediaSession{
		{Title: "Live", State: "playing", HasPosition: true, Duration: math.Inf(1), Rate: 1},
		{Title: "x\xff", State: "weird", Actions: []string{"play", "dance"}, HasPosition: true, Duration: 10, Position: math.NaN()},
		{State: "paused", HasPosition: true, Duration: 2e9, Position: 1, Rate: 20},
		{Title: strings.Repeat("é", 400), State: "playing", Rate: math.NaN()},
	} {
		f := s.Fit()
		got, err := DecodeMediaSession(f.Encode())
		if err != nil {
			t.Errorf("%+v: fit %+v does not decode: %v", s, f, err)
			continue
		}
		if got.HasPosition || slices.Contains(got.Actions, "dance") {
			t.Errorf("%+v: decoded %+v", s, got)
		}
	}
}
