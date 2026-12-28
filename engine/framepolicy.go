package engine

import (
	"net/url"

	"browser/internal/framepolicy"
	"browser/internal/origin"
	"browser/netload"
)

// frameAllowed reports whether the response (final URL u) may be shown
// in a frame whose parent document is parent (CSP frame-ancestors,
// X-Frame-Options: internal/framepolicy, which the browser also applies
// to sandboxed tabs' frames).
func frameAllowed(resp *netload.Response, parent *docState, u *url.URL) bool {
	if resp.Header == nil {
		return true
	}
	var ancestors []origin.Origin
	for a, i := parent, 0; a != nil && i < 64; a, i = a.parent, i+1 {
		ancestors = append(ancestors, a.org)
	}
	return framepolicy.Allowed(resp.Header, ancestors, u)
}
