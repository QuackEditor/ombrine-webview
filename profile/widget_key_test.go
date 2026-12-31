package profile

import (
	"net/url"
	"testing"
)

// A widget's site key is its scheme-qualified origin, never a bare host
// name, and its storage site is the same (docs/widgets.md).
func TestWidgetSiteKey(t *testing.T) {
	const id = "k3vqm7xdprtuwyzbcefghjn4a5"
	want := "app://" + id
	for _, s := range []string{"app://" + id + "/", "app://" + id + "/x/y.html?q", "blob:app://" + id + "/2b9f1c0e-0000-4000-8000-000000000000"} {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := SiteKey(u); got != want {
			t.Errorf("SiteKey(%q) = %q, want %q", s, got, want)
		}
	}
	for _, s := range []string{"app://example.com/", "app://" + id + ":2/", "app://u@" + id + "/", "app:" + id} {
		u, err := url.Parse(s)
		if err != nil {
			continue
		}
		if got := SiteKey(u); got != "" {
			t.Errorf("SiteKey(%q) = %q", s, got)
		}
	}
	if got := SiteOf(want); got != want {
		t.Errorf("SiteOf(%q) = %q", want, got)
	}
	// a host that looks like the ID is a different site
	u, _ := url.Parse("https://" + id + "/")
	if SiteKey(u) == want {
		t.Error("a web host collided with a widget key")
	}
}
