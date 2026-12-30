//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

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

// Opaque documents get Pointer Lock and fullscreen through the browser,
// naming no site ("null"): a sandboxed frame with allow-pointer-lock,
// a data: page.
func TestTabOpaqueLocks(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0"><iframe sandbox="allow-scripts allow-pointer-lock"
style="border:0;width:160px;height:100px" srcdoc="<body style='margin:0'><div id=b style='width:160px;height:100px'>x</div><script>b.onclick = () => b.requestPointerLock()</script>"></iframe>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var calls []string
	note := func(s string) { mu.Lock(); calls = append(calls, s); mu.Unlock() }
	var tab *Tab
	w := newWatcher()
	tab, err := Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnPointerLock: func(on bool, origin string) {
			if on {
				note("lock " + origin)
			}
		},
		OnFullscreen: func(on bool, origin string) {
			if on {
				note("full " + origin)
				go tab.SetFullscreenState(true)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	saw := func(want string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			mu.Lock()
			for _, c := range calls {
				if c == want {
					mu.Unlock()
					return
				}
			}
			mu.Unlock()
			if time.Now().After(deadline) {
				mu.Lock()
				defer mu.Unlock()
				t.Fatalf("no %q: %q (exit %+v)", want, calls, tab.Exit())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	time.Sleep(200 * time.Millisecond) // the frame's document
	click(tab, 80, 50)
	saw("lock null")
	tab.SetPointerLockState(false)

	tab.Navigate(`data:text/html,<title>d</title><body style="margin:0"><div id=b style="width:160px;height:100px">x</div><script>b.onclick = () => b.requestFullscreen()</script>`)
	w.until(t, "the data: page", func(s proto.State, img *image.RGBA) bool { return s.Title == "d" && img != nil })
	click(tab, 80, 50)
	saw("full null")
}
