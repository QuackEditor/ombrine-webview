package host

import (
	"net/http"
	"testing"

	"browser/netload"
)

// The host's own filter (before the encoder's): no cookies, and the
// browser's response is left as it was.
func TestWithoutSecretHeaders(t *testing.T) {
	r := &netload.Response{Header: http.Header{"Set-Cookie": {"a=1"}, "Content-Type": {"text/html"}}}
	c := withoutSecretHeaders(r)
	if c.Header.Get("Set-Cookie") != "" || c.Header.Get("Content-Type") != "text/html" {
		t.Fatalf("%v", c.Header)
	}
	if r.Header.Get("Set-Cookie") != "a=1" {
		t.Fatal("the browser's response was changed")
	}
	plain := &netload.Response{Header: http.Header{"Content-Type": {"text/html"}}}
	if withoutSecretHeaders(plain) != plain {
		t.Fatal("a response without secrets should not be copied")
	}
}
