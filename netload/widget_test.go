package netload

import (
	"net/url"
	"testing"

	"browser/internal/whatwgurl"
)

// app: documents are secure contexts, and only valid widget URLs are
// (docs/widgets.md).
func TestWidgetPotentiallyTrustworthy(t *testing.T) {
	const id = "k3vqm7xdprtuwyzbcefghjn4a5"
	for _, s := range []string{"app://" + id + "/", "app://" + id + "/a/b.html?x#y", "blob:app://" + id + "/2b9f1c0e-0000-4000-8000-000000000000"} {
		rec, ok := whatwgurl.Parse(s, nil)
		if !ok {
			t.Fatalf("parse %q", s)
		}
		if !IsPotentiallyTrustworthy(rec.NetURL()) {
			t.Errorf("%q is not a secure context", s)
		}
	}
	for _, s := range []string{"app://example.com/", "app://" + id + ":1/", "app://u@" + id + "/", "app:" + id, "app://K3VQM7XDPRTUWYZBCEFGHJN4A5/"} {
		u, err := url.Parse(s)
		if err != nil {
			continue
		}
		if IsPotentiallyTrustworthy(u) {
			t.Errorf("%q is a secure context", s)
		}
	}
}
