package ui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/engine"
	"browser/platform"
)

// TestUITabTakesWindowFocus: the window's focus events reach only the
// active tab, so a tab that was active when the window lost focus must
// take the window's current focus when it is activated again. Otherwise
// it keeps reporting a blurred window: no caret, no :focus styles and
// document.hasFocus() false until the next focus change.
func TestUITabTakesWindowFocus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>-</title><script>
setInterval(() => { document.title = document.hasFocus() ? "focused" : "blurred" }, 20)
</script>`))
	}))
	defer srv.Close()
	h := startBrowse(t, Config{Home: srv.URL + "/a"})
	h.win.Inject(platform.FocusEvent{Focused: true})
	h.waitTitle("focused")

	// The window loses focus with tab A active; another program then
	// opens a link, which becomes the active tab B.
	h.win.Inject(platform.FocusEvent{Focused: false})
	h.waitTitle("blurred")
	var a *tab
	h.call(func() {
		a = h.b.cur()
		h.b.newTab(srv.URL + "/b")
	})
	h.waitTitle("blurred")

	// The window regains focus while B is active, then the user goes back to A.
	h.win.Inject(platform.FocusEvent{Focused: true})
	h.waitTitle("focused")
	h.call(func() { h.b.switchTab(h.b.tabIndex(a)) })
	h.waitTitle("focused")

	// And the other way: leaving the window, then switching tabs.
	h.win.Inject(platform.FocusEvent{Focused: false})
	h.waitTitle("blurred")
	h.call(func() { h.b.switchTab(h.b.tabIndex(a) + 1) })
	h.waitTitle("blurred")

	// Closing the active tab activates A without a tab switch of its own:
	// closeTab moves b.active before switchTab runs.
	h.win.Inject(platform.FocusEvent{Focused: true})
	h.waitTitle("focused")
	h.call(func() {
		if h.b.cur() == a {
			h.t.Error("tab B is not active")
		}
		h.b.closeTab(h.b.active)
		if h.b.cur() != a {
			h.t.Error("closing B did not activate A")
		}
	})
	h.waitTitle("focused")
}

// A page that replaces a tab's page without a tab switch (an internal
// page handing off to the web, a restarted tab process) is made from
// tabPageConfig: it starts with the window's focus too.
func TestUIReplacedPageTakesWindowFocus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>web</title>`))
	}))
	defer srv.Close()
	h := startBrowse(t, Config{Home: srv.URL + "/"})
	h.waitTitle("web")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, focused := range []bool{false, true} {
		h.win.Inject(platform.FocusEvent{Focused: focused})
		var p *engine.Page
		h.call(func() { p = h.b.newEnginePage(h.b.cur()) })
		got, err := p.AgentEval(ctx, `document.hasFocus()`, nil, 64)
		p.Close()
		if want := fmt.Sprint(focused); err != nil || got != want {
			t.Fatalf("hasFocus of a page made while the window focus is %t = %s, %v", focused, got, err)
		}
	}
}
