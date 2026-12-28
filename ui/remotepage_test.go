package ui

import (
	"strings"
	"testing"
)

// The address bar shows a tab's claimed URL only within the committed
// document's origin, and never with credentials.
func TestShownTabURL(t *testing.T) {
	long := "http://bank.example" + strings.Repeat("a", 5000) + "@127.0.0.1:8080/"
	for _, c := range []struct{ committed, claimed, want string }{
		{"", "https://a.example/", ""},
		{"https://a.example/x", "https://a.example/y#f", "https://a.example/y#f"},
		{"https://a.example/x", "https://b.example/", "https://a.example/x"},
		{"https://a.example/x", "https://u:p@a.example/y", "https://a.example/y"},
		{"https://a.example/x", "view-source:https://a.example/x", "view-source:https://a.example/x"},
		{"https://a.example/x", "view-source:https://b.example/", "https://a.example/x"},
		{"https://u:p@a.example/x", "https://b.example/", "https://a.example/x"},
		{"http://127.0.0.1:8080/", long, "http://127.0.0.1:8080/"},
		{"https://a.example/x", "javascript:alert(1)", "https://a.example/x"},
		{"https://a.example/x", "data:text/html,x", "data:"},
		{"https://a.example/x", "about:blank", "about:blank"},
		{"data:text/html,x", "data:text/html,y", "data:"},
		{"https://evil.example/", "blob:https://bank.example" + strings.Repeat("a", 5000) + "@evil.example/id", "about:blank"},
		{"https://a.example/", "blob:https://a.example/id", "about:blank"},
		{"https://a.example/", "HTTPS://A.EXAMPLE/p", "https://A.EXAMPLE/p"},
	} {
		if got := shownTabURL(c.committed, c.claimed); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.committed, c.claimed[:min(len(c.claimed), 40)], got, c.want)
		}
	}
}
