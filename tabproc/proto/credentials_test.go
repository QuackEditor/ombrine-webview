package proto

import (
	"bytes"
	"testing"
)

func TestCredentialBounds(t *testing.T) {
	for _, b := range [][]byte{nil, []byte(`{`), bytes.Repeat([]byte(" "), MaxCredentials+1)} {
		var q Credentials
		if DecodeCredentials(b, &q) == nil {
			t.Fatal("accepted malformed/oversize request")
		}
	}
	if EncodeCredentials(CredentialResult{Password: string(bytes.Repeat([]byte("x"), MaxCredentials))}) != nil {
		t.Fatal("oversize response")
	}
	q := Credentials{Op: "choose", Doc: 12, Request: 3}
	var got Credentials
	if DecodeCredentials(EncodeCredentials(q), &got) != nil || got.Doc != q.Doc || got.Request != q.Request {
		t.Fatal("roundtrip")
	}
}
