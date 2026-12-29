package ui

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"browser/engine"
	"browser/tabproc/host"
)

// "Save link as" from a sandboxed document of a tab process (an opaque
// opener) sends neither the site's SameSite=Strict cookie nor a
// referrer; from a page of this process it sends both.
func TestSaveURLOpaqueOpener(t *testing.T) {
	type seen struct{ cookie, referer string }
	var mu sync.Mutex
	var got []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file.bin":
			mu.Lock()
			got = append(got, seen{r.Header.Get("Cookie"), r.Header.Get("Referer")})
			mu.Unlock()
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("data"))
		default:
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "secret", Path: "/", SameSite: http.SameSiteStrictMode})
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<title>Page</title>"))
		}
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL+"/")
	h.waitFor("the page", func(b *Browser) bool { return b.cur().title == "Page" })
	m := engine.ContextMenu{PageURL: srv.URL + "/", FrameURL: srv.URL + "/"}
	for i, from := range []*openerRef{nil, {opener: host.OpenerFromURL("")}} {
		h.onUI(func(b *Browser) { b.saveURL(srv.URL+"/file.bin", m, from) })
		waitUntil(t, "the download's request", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(got) > i
		})
		mu.Lock()
		s := got[i]
		mu.Unlock()
		if opaque := from != nil; opaque != (s.cookie == "" && s.referer == "") {
			t.Errorf("opaque opener %v: cookie %q referer %q", opaque, s.cookie, s.referer)
		}
	}
}
