//go:build js && wasm

package netload

import (
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// UseHostFetch selects the browser's Fetch API for external HTTP(S) hops.
// Call during startup, before creating loaders. The embedded HTTP site
// still goes through the in-process dialer.
func UseHostFetch(embeddedHost string) {
	// On js/wasm a Transport with no dial hooks uses Fetch, including
	// AbortController for cancellation and streaming response bodies.
	tr := &http.Transport{}
	hostFetch = func(req *http.Request, class netClass) (*http.Response, error) {
		u := req.URL
		if u.Scheme == "http" && strings.EqualFold(u.Hostname(), embeddedHost) && effectivePort(u) == "80" {
			return nil, http.ErrSkipAltProtocol
		}
		if err := class.hostAllowed(u.Hostname()); err != nil {
			return nil, err
		}
		if u.User != nil {
			return nil, ErrInvalidURL
		}
		r := req.Clone(req.Context())
		// Ombrine adds this navigation hint, which would otherwise
		// force a CORS preflight even for a simple GET.
		r.Header.Del("Upgrade-Insecure-Requests")
		for name, values := range r.Header {
			if IsForbiddenRequestHeader(name) || strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "User-Agent") {
				delete(r.Header, name)
				continue
			}
			// Headers.append throws synchronously on invalid names or
			// non-ByteString values, before Fetch can reject the request.
			for _, value := range values {
				if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) ||
					strings.IndexFunc(value, func(r rune) bool { return r > 255 }) >= 0 {
					if r.Body != nil {
						r.Body.Close()
					}
					return nil, fmt.Errorf("netload: invalid header for browser Fetch")
				}
			}
		}
		r.Header.Set("js.fetch:mode", "cors")
		r.Header.Set("js.fetch:credentials", "omit")
		// Manual redirects are opaque. Following them inside Fetch would
		// assign the final document to the original URL's origin.
		r.Header.Set("js.fetch:redirect", "error")
		resp, err := tr.RoundTrip(r)
		if err != nil {
			return nil, fmt.Errorf("browser Fetch failed (check CORS and redirects): %w", err)
		}
		// Fetch already decoded the body, even when CORS hides the
		// encoding header and exposes the compressed content length.
		if r.Method != http.MethodHead {
			resp.Header.Del("Content-Encoding")
			resp.Header.Del("Content-Length")
			resp.ContentLength = -1
		}
		return resp, nil
	}
}
