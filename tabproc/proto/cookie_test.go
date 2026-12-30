package proto

import (
	"strings"
	"testing"
)

func TestDocCookieCodec(t *testing.T) {
	c := DocCookie{Doc: 7, URL: "https://a.example/p", Line: "k=v; Path=/"}
	got, err := DecodeDocCookie(c.Encode())
	if err != nil || got != c {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if (DocCookie{Doc: 1, Line: strings.Repeat("x", MaxCookieLine+1)}).Encode() != nil {
		t.Error("an oversized line encoded")
	}
	for _, b := range [][]byte{nil, {1}, DocCookie{URL: "x"}.Encode(), append(c.Encode(), 0)} {
		if _, err := DecodeDocCookie(b); err == nil {
			t.Errorf("decoded %x", b)
		}
	}
	// a long reply is cut at a cookie boundary, within the limit
	var parts []string
	for i := 0; len(strings.Join(parts, "; ")) < MaxCookieReply+5000; i++ {
		parts = append(parts, "c"+strings.Repeat("v", 3000))
	}
	s, err := DecodeCookieReply(EncodeCookieReply(strings.Join(parts, "; ")))
	if err != nil || len(s) > MaxCookieReply || strings.HasSuffix(s, ";") || !strings.HasPrefix(s, parts[0]) || len(s)%(3001+2) != 3001 {
		t.Errorf("cut reply: len %d, err %v", len(s), err)
	}
	if s, _ := DecodeCookieReply(EncodeCookieReply(strings.Repeat("v", MaxCookieReply+1))); s != "" {
		t.Errorf("one cookie past the limit: len %d", len(s))
	}
	if _, err := DecodeCookieReply([]byte{0xff, 0xff, 0xff, 0xff}); err == nil {
		t.Error("a bad reply decoded")
	}
}
