package whatwgurl

import (
	"bytes"
	"strings"

	"browser/internal/widgetid"
)

// app: URLs (docs/widgets.md). widget is a non-special scheme, so the
// URL Standard alone would give it an opaque host and an opaque origin.
// The browser gives each widget a tuple origin, app://<id>, so every
// spelling of a widget URL must have one canonical form: after the
// standard parse, the host is lower-cased and must be a widget ID, and
// anything that could alias a widget or a path is refused.

// fixWidget checks a app: record in place, lower-casing its host. It
// reports false if the record is not an acceptable widget URL. Records of
// other schemes are left alone and accepted.
func fixWidget(u *URL) bool {
	if u.Scheme != widgetid.Scheme {
		return true
	}
	// An authority with a host, no userinfo, no port (an empty port
	// parses to none and serializes the same), and a hierarchical path.
	if u.Opaque || !u.HasHost || u.Username != "" || u.Password != "" || u.Port >= 0 {
		return false
	}
	// The opaque-host parser keeps ASCII as given and percent-encodes
	// the rest, so a '%', a dot or any non-base32 byte fails here.
	h := u.Host
	if len(h) > 64 {
		return false
	}
	h = strings.ToLower(h)
	if !widgetid.Valid(h) {
		return false
	}
	u.Host = h
	for _, seg := range u.Path {
		if !widgetSegmentOK(seg) {
			return false
		}
	}
	return true
}

// widgetSegmentOK accepts a path segment made only of unreserved
// characters, sub-delimiters, ':', '@' and well-formed percent escapes
// (so net/url, NetURL and every layer after it read the URL the same
// way: no '\', '|', '^', brackets or stray '%'), then decodes it once
// and refuses encoded separators, NUL and encoded dot segments (the
// parser already removed literal "." and ".." segments).
func widgetSegmentOK(seg string) bool {
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("-._~!$&'()*+,;=:@", c) >= 0:
		case c == '%' && i+2 < len(seg) && isHex(seg[i+1]) && isHex(seg[i+2]):
			i += 2
		default:
			return false
		}
	}
	if !strings.Contains(seg, "%") {
		return true
	}
	d := PercentDecode(seg)
	if bytes.IndexByte(d, '/') >= 0 || bytes.IndexByte(d, '\\') >= 0 || bytes.IndexByte(d, 0) >= 0 {
		return false
	}
	return string(d) != "." && string(d) != ".."
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
