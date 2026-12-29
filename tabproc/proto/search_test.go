package proto

import (
	"strings"
	"testing"
)

func TestSearchCodec(t *testing.T) {
	q := SearchReq{Q: "go lang", Offset: "30"}
	got, err := DecodeSearchReq(q.Encode())
	if err != nil || got != q {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []SearchReq{{}, {Q: " x"}, {Q: "x", Offset: "3a"}, {Q: strings.Repeat("x", 2049)}, {Q: "x", Offset: "1234567"}} {
		if _, err := DecodeSearchReq(bad.Encode()); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	h := SearchHead{Status: 200, ContentType: "text/html"}.Encode()
	st, n, err := DecodeSearchHeadLen([4]byte(h[:4]))
	if err != nil || st != 200 || n != 9 || string(h[4:]) != "text/html" {
		t.Errorf("%d %d %v", st, n, err)
	}
	if _, _, err := DecodeSearchHeadLen([4]byte{0, 0, 0, 0}); err == nil {
		t.Error("status 0 accepted")
	}
}

func FuzzDecodeSearchReq(f *testing.F) {
	f.Add(SearchReq{Q: "a", Offset: "1"}.Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		if q, err := DecodeSearchReq(b); err == nil {
			if q2, err := DecodeSearchReq(q.Encode()); err != nil || q2 != q {
				t.Fatalf("%+v", q)
			}
		}
	})
}
