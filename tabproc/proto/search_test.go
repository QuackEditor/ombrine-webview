package proto

import (
	"strings"
	"testing"

	"browser/internal/ddgsearch"
)

func TestSearchCodec(t *testing.T) {
	q := SearchReq{Q: "go lang", Offset: "30"}
	got, err := DecodeSearchReq(q.Encode())
	if err != nil || got != q {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := DecodeSearchReq(SearchReq{}.Encode()); err != nil {
		t.Error("empty terms refused")
	}
	for _, bad := range []SearchReq{{Q: " x"}, {Q: "x", Offset: "3a"}, {Q: strings.Repeat("x", 2049)}, {Q: "x", Offset: "1234567"}} {
		if _, err := DecodeSearchReq(bad.Encode()); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	h := SearchHead{Status: 200, ContentType: "text/html"}.Encode()
	got2, n, err := DecodeSearchHead([SearchHeadLen]byte(h[:SearchHeadLen]))
	if err != nil || got2.Status != 200 || n != 9 || string(h[SearchHeadLen:]) != "text/html" {
		t.Errorf("%+v %d %v", got2, n, err)
	}
	if _, _, err := DecodeSearchHead([SearchHeadLen]byte{}); err == nil {
		t.Error("status 0 accepted")
	}
	// Clean is idempotent: a query cut at MaxQuery before a space, or
	// inside a character, decodes after the engine cleaned it.
	for _, raw := range []string{strings.Repeat("a", 2047) + " b", strings.Repeat("a", 2047) + "é"} {
		q, _ := ddgsearch.Clean(raw, "")
		if _, err := DecodeSearchReq(SearchReq{Q: q}.Encode()); err != nil {
			t.Errorf("cleaned %d-byte query refused", len(q))
		}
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
