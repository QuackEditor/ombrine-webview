package tab

import (
	"net/url"
	"strings"
	"testing"

	"browser/tabproc/proto"
)

// Only the origin and path go to the browser (no user info); a long query or fragment
// (history.pushState, location.hash) never turns document.cookie off.
func TestCookiePathURL(t *testing.T) {
	u, _ := url.Parse("https://user@shop.example:8443/a/b?q=" + strings.Repeat("x", 20000) + "#" + strings.Repeat("y", 20000))
	if got := cookiePathURL(u); got != "https://shop.example:8443/a/b" {
		t.Errorf("got %q", got)
	}
	if (proto.DocCookie{Doc: 1, URL: cookiePathURL(u)}).Encode() == nil {
		t.Error("not encodable")
	}
	long, _ := url.Parse("https://shop.example/" + strings.Repeat("p", 20000))
	if got := cookiePathURL(long); got != "" {
		t.Errorf("a path past the limit: len %d", len(got))
	}
}
