//go:build (linux && !android && !nogpu) || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// A click makes the page fullscreen through the browser; the browser
// leaving fullscreen (Escape) reaches the page; a new document leaves.
func TestTabFullscreen(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0"><div id=b style="width:160px;height:100px">x</div><script>
document.onfullscreenchange = () => document.title = document.fullscreenElement ? "full" : "left"
document.onfullscreenerror = () => document.title = "fs error"
b.onclick = () => b.requestFullscreen().catch(e => document.title = "rejected " + e.name)
if (!document.fullscreenEnabled) document.title = "disabled"
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var calls []string
	var tab *Tab
	w := newWatcher()
	tab, err := Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnFullscreen: func(on bool, origin string) {
			mu.Lock()
			if on {
				calls = append(calls, "on "+origin)
			} else {
				calls = append(calls, "off")
			}
			mu.Unlock()
			if on {
				go tab.SetFullscreenState(true) // the window went fullscreen
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	title := func(want string) {
		t.Helper()
		w.until(t, want, func(s proto.State, _ *image.RGBA) bool { return s.Title == want })
	}
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	click(tab, 80, 50)
	title("full")
	tab.SetFullscreenState(false) // Escape
	title("left")
	time.Sleep(1200 * time.Millisecond) // the engine's re-entry delay after a user exit
	click(tab, 80, 50)
	title("full")
	tab.Navigate(srv.URL + "/2")
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		got := append([]string(nil), calls...)
		mu.Unlock()
		if len(got) == 3 && got[2] == "off" {
			if got[0] != "on "+srv.URL || got[1] != "on "+srv.URL {
				t.Fatalf("calls %q", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("calls %q", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
