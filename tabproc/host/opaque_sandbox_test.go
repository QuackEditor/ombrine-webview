//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// Opaque documents in a tab process load their subresources, with no
// origin's authority: a sandboxed frame, a data: frame (and one inside
// it), and a CSP-sandboxed page. The sandboxed frame's image goes
// without the site's SameSite=Strict cookie, which the page's own
// image carries.
func TestTabOpaqueFrames(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	hits := map[string]string{} // path: Cookie
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			mu.Lock()
			hits[r.URL.Path] = r.Header.Get("Cookie")
			mu.Unlock()
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "no-store")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/sb":
			w.Write([]byte(`<img src="/sb.png">`))
		case "/csp":
			w.Header().Set("Content-Security-Policy", "sandbox")
			w.Write([]byte(`<title>csp</title><img src="/csp.png">`))
		default:
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s", Path: "/", SameSite: http.SameSiteStrictMode})
			// a data: frame, and in it another (spaces encoded per level)
			outer := "<img%20src=" + srv.URL + "/data.png><iframe%20src='data:text/html,<img%2520src=" + srv.URL + "/data2.png>'></iframe>"
			fmt.Fprintf(w, `<title>top</title><img src="/top.png"><iframe sandbox src="/sb"></iframe><iframe src="data:text/html,%s"></iframe>`, outer)
		}
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	wait := func(paths ...string) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for {
			mu.Lock()
			missing := []string{}
			for _, p := range paths {
				if _, ok := hits[p]; !ok {
					missing = append(missing, p)
				}
			}
			mu.Unlock()
			if len(missing) == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("not loaded: %v (exit %+v)", missing, tab.Exit())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "top" })
	wait("/top.png", "/sb.png", "/data.png", "/data2.png") // the first load done
	// a second load: the cookie set by the first goes with same-site requests
	mu.Lock()
	clear(hits)
	mu.Unlock()
	if err := tab.Navigate(srv.URL + "/?again"); err != nil {
		t.Fatal(err)
	}
	wait("/top.png", "/sb.png", "/data.png", "/data2.png")
	mu.Lock()
	if hits["/top.png"] == "" {
		t.Error("the page's image went without its cookie")
	}
	for _, p := range []string{"/sb.png", "/data.png", "/data2.png"} {
		if hits[p] != "" {
			t.Errorf("%s went with cookie %q", p, hits[p])
		}
	}
	mu.Unlock()
	if err := tab.Navigate(srv.URL + "/csp"); err != nil {
		t.Fatal(err)
	}
	wait("/csp.png")
	mu.Lock()
	if c := hits["/csp.png"]; c != "" {
		t.Errorf("the CSP-sandboxed page's image went with cookie %q", c)
	}
	mu.Unlock()
}
