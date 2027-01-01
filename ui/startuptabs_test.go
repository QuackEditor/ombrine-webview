package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// URLs given after the first on the command line open in further tabs,
// with a hand-off's checks (no remote file: URL); the first one's tab
// stays active.
func TestStartupMoreTabs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><title>Page %s</title>`, r.URL.Path[1:])
	}))
	t.Cleanup(srv.Close)
	h := startTabs(t, Config{Home: srv.URL + "/a", MoreTabs: []string{srv.URL + "/b", "file://server/share/page.html", srv.URL + "/c"}}, false)
	h.waitFor("three tabs", func() bool {
		return len(h.b.tabs) == 3 && tabTitle(h.b.tabs[0]) == "Page a" && tabTitle(h.b.tabs[1]) == "Page b" && tabTitle(h.b.tabs[2]) == "Page c"
	})
	var active string
	var n int
	h.on(func() { active, n = tabTitle(h.b.cur()), len(h.b.tabs) })
	if active != "Page a" {
		t.Errorf("active tab %q, want the first URL's", active)
	}
	if n != 3 {
		t.Errorf("%d tabs: a remote file: URL opened (hand-off checks)", n)
	}
}
