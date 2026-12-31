package proto

import (
	"math"
	"testing"
	"time"
)

func TestLifecycleBounds(t *testing.T) {
	for _, v := range []Lifecycle{{Busy: -1}, {Busy: 25 * time.Hour}, {Weight: -1}, {Weight: 1 << 45}} {
		if _, err := DecodeLifecycle(v.Encode()); err == nil {
			t.Fatalf("accepted %+v", v)
		}
	}
	v := Lifecycle{Busy: time.Second, Weight: 123, MayPrompt: true}
	got, err := DecodeLifecycle(v.Encode())
	if err != nil || got != v {
		t.Fatal(got, err)
	}
	for _, v := range []DiscardSnapshot{{URL: "x", ScrollX: math.NaN()}, {URL: "x", ScrollY: math.Inf(1)}, {URL: "x", ScrollY: -1}} {
		if _, err := DecodeDiscardSnapshot(v.Encode()); err == nil {
			t.Fatal("invalid scroll accepted")
		}
	}
}
