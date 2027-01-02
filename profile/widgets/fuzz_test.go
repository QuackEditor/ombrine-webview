package widgets

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The checks on untrusted names, paths and servers never panic, and what
// they accept keeps their promises.
func FuzzChecks(f *testing.F) {
	for _, s := range []string{"index.html", "a/b.js", "../x", "https://api.example:8443", "wss://x", "Nom\u202e", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if ValidPath(s) {
			if len(s) > MaxPathBytes || strings.HasPrefix(s, "/") || strings.Contains(s, "..") && strings.Contains("/"+s+"/", "/../") {
				t.Fatalf("path %q accepted", s)
			}
		}
		if ValidServer(s) {
			rest, okHTTPS := strings.CutPrefix(s, "https://")
			if !okHTTPS {
				rest, _ = strings.CutPrefix(s, "wss://")
			}
			if rest == s || strings.ContainsAny(rest, "/@*[]") || strings.ToLower(s) != s {
				t.Fatalf("server %q accepted", s)
			}
		}
		n := CleanName(s)
		if utf8.RuneCountInString(n) > MaxNameRunes || !utf8.ValidString(n) || strings.ContainsAny(n, "\x00\n\u202e\u200f") {
			t.Fatalf("name %q cleaned to %q", s, n)
		}
	})
}
