package ui

import "testing"

// about:search goes to the tab process (it builds the results), other
// internal pages stay in the browser; the address bar shows a search
// claim rebuilt from its terms.
func TestRemoteSearchURLs(t *testing.T) {
	for u, want := range map[string]bool{
		"about:settings": true, "about://newtab": true, "about:SEARCH?q=x": false,
		"about:search": false, "about:blank": false, "https://example.com/": false,
	} {
		if internalURL(u) != want {
			t.Errorf("internalURL(%q) = %v", u, !want)
		}
	}
	for claim, want := range map[string]string{
		"about:search?q=go+lang&s=30":  "about:search?q=go+lang&s=30",
		"about:search?s=x1&q=%20go%20": "about:search?q=go",
		"about:search":                 "about:search",
		"about:searchx?q=a":            "",
		"https://example.com/?q=a":     "",
	} {
		if got := searchClaim(claim); got != want {
			t.Errorf("searchClaim(%q) = %q, want %q", claim, got, want)
		}
	}
}
