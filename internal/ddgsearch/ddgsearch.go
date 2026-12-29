// Package ddgsearch holds what the browser and its tab processes share
// about about:search: the DuckDuckGo HTML endpoint, the query an
// about:search URL carries, and the request for it. The engine builds
// the results page (engine/search.go); with tab processes the browser
// makes the request for the tab (tabproc/host/search.go), so both must
// agree on it.
package ddgsearch

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// Endpoint is DuckDuckGo's HTML endpoint.
const Endpoint = "https://html.duckduckgo.com/html/"

// MaxQuery bounds the search terms (bytes).
const MaxQuery = 2048

// Query returns the terms (q) and the result offset (s, digits only,
// at most 6) of an about:search URL.
func Query(u *url.URL) (q, offset string) {
	raw := u.RawQuery
	if raw == "" {
		if i := strings.IndexByte(u.Opaque, '?'); i >= 0 {
			raw = u.Opaque[i+1:]
		}
	}
	v, _ := url.ParseQuery(raw)
	return Clean(v.Get("q"), v.Get("s"))
}

// Clean bounds terms and an offset as Query does; cleaning its result
// again changes nothing.
func Clean(q, offset string) (string, string) {
	if len(q) > MaxQuery {
		n := MaxQuery
		for n > 0 && !utf8.RuneStart(q[n]) {
			n-- // not inside a character
		}
		q = q[:n]
	}
	q = strings.TrimSpace(q)
	if len(offset) > 6 {
		offset = ""
	}
	for _, c := range offset {
		if c < '0' || c > '9' {
			offset = ""
			break
		}
	}
	return q, offset
}

// RequestURL is the endpoint's URL for terms q at offset.
func RequestURL(endpoint, q, offset string) (*url.URL, error) {
	ep, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	v := url.Values{"q": {q}}
	if offset != "" {
		v.Set("s", offset)
		v.Set("dc", offset)
	}
	ep.RawQuery = v.Encode()
	return ep, nil
}
