package proto

import (
	"strings"
	"testing"
)

func TestOpaqueClientCodec(t *testing.T) {
	o := OpaqueClient{Parent: 3, ID: 0, Sandbox: true, URL: "data:text/html,x"}
	got, err := DecodeOpaqueClient(o.Encode())
	if err != nil || got != o {
		t.Fatalf("%+v %v", got, err)
	}
	// a long data: URL goes as none (the browser records about:blank)
	long := OpaqueClient{Parent: 3, URL: "data:text/html," + strings.Repeat("x", 4096)}
	if got, err := DecodeOpaqueClient(long.Encode()); err != nil || got.URL != "" {
		t.Errorf("long URL: %q %v", got.URL, err)
	}
	for name, b := range map[string][]byte{
		"neither":  OpaqueClient{URL: "x"}.Encode(),
		"short":    {1, 2},
		"trailing": append(o.Encode(), 0),
		"bad bool": {3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 7, 0, 0, 0, 0},
	} {
		if _, err := DecodeOpaqueClient(b); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func FuzzDecodeOpaqueClient(f *testing.F) {
	f.Add(OpaqueClient{Parent: 3, Sandbox: true, URL: "data:,"}.Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		o, err := DecodeOpaqueClient(b)
		if err != nil {
			return
		}
		if o.Parent == 0 && o.ID == 0 || len(o.URL) > maxOpaqueURL {
			t.Fatalf("%+v", o)
		}
		if g, err := DecodeOpaqueClient(o.Encode()); err != nil || g != o {
			t.Fatalf("round trip %+v: %+v %v", o, g, err)
		}
	})
}
