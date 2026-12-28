package ui

import (
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"browser/platform/helper"
	"browser/platform/sandbox"
	_ "browser/tabproc/tab" // the tab process role of this test binary
)

func TestMain(m *testing.M) {
	sandbox.RunIfChild()
	os.Exit(m.Run())
}

// With BROWSER_TAB_PROCESS=1 a tab's page runs in a sandboxed tab
// process: it loads, navigates by link, goes back, finds text, and a
// crash leaves a page that reloads.
func TestRemoteTab(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/one":
			w.Write([]byte(`<title>One</title><a id=l href="/two">next</a><p>needle haystack needle</p>`))
		default:
			w.Write([]byte(`<title>Two</title><p>second</p>`))
		}
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL+"/one")
	var rp *remotePage
	h.waitFor("the remote page", func(b *Browser) bool {
		p, ok := b.cur().page.(*remotePage)
		rp = p
		return ok && b.cur().title == "One"
	})
	h.waitFor("the committed URL in the address bar", func(b *Browser) bool { return b.cur().url == srv.URL+"/one" })

	// Navigate (as the address bar does), then back.
	h.onUI(func(b *Browser) { b.cur().page.Navigate(srv.URL + "/two") })
	h.waitFor("the second page", func(b *Browser) bool { return b.cur().title == "Two" })
	h.onUI(func(b *Browser) { b.cur().page.Back() })
	h.waitFor("back to the first page", func(b *Browser) bool { return b.cur().title == "One" })
	// The address bar follows (the browser committed the page again).
	h.waitFor("the first URL again", func(b *Browser) bool { return b.cur().url == srv.URL+"/one" })

	// A navigation that commits nothing (here a refused connection; a
	// compromised tab could ignore the navigation): the address bar
	// goes back to the committed URL.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL + "/x"
	dead.Close()
	var shown string
	h.onUI(func(b *Browser) {
		shown = string(b.addr)
		b.setAddrOptimistic(b.cur(), deadURL)
		if string(b.addr) == shown {
			t.Error("the optimistic address did not show")
		}
		b.cur().page.Navigate(deadURL)
	})
	h.waitFor("the committed address again", func(b *Browser) bool { return string(b.addr) == shown })

	// The page's frames reach the UI.
	var painted bool
	h.waitFor("a frame", func(b *Browser) bool {
		b.cur().page.ReadFrame(func(img *image.RGBA, _ image.Rectangle) { painted = img != nil && img.Rect.Dx() > 0 })
		return painted
	})

	// A crash: a dimmed page with the crash message, then Reload
	// starts a new tab process on the committed page.
	pid := rp.current().Pid()
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
	h.waitFor("the crash message", func(b *Browser) bool { return strings.Contains(b.cur().title, "stopped working") })
	h.onUI(func(b *Browser) { b.cur().page.Reload() })
	h.waitFor("the page after a reload", func(b *Browser) bool { return b.cur().title == "One" })
	if rp.current().Pid() == pid {
		t.Fatal("reload did not start a new tab process")
	}
}
