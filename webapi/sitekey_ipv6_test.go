package webapi

import (
	"net/url"
	"testing"

	"browser/internal/origin"
	"browser/profile"
)

// In-process windows and the broker key a site the same way, IPv6
// literals included, so their channels and locks meet.
func TestSiteKeyMatchesProfile(t *testing.T) {
	for _, s := range []string{"http://[::1]:8080", "https://www.example.co.uk", "http://127.0.0.1:3000"} {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		o := origin.FromURL(u)
		if got, want := siteKey(o), profile.SiteOf(s); got != want {
			t.Errorf("%s: siteKey %q, SiteOf %q", s, got, want)
		}
	}
}
