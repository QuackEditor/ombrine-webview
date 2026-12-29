//go:build (linux && !android && !nogpu) || (windows && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// A click locks the pointer through the browser; locked moves reach the
// page as movementX/Y; the browser's unlock (Escape) ends it in the
// page; a lock without a click is refused; a new document's lock ends.
func TestTabPointerLock(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0"><div id=b style="width:160px;height:100px">x</div><script>
let moved = 0
document.onpointerlockchange = () => document.title = document.pointerLockElement ? "locked" : "unlocked " + moved
document.onpointerlockerror = () => document.title = "lock error"
document.onmousemove = e => { if (document.pointerLockElement) moved += e.movementX }
b.onclick = () => b.requestPointerLock()
if (location.hash == "#nogesture") b.requestPointerLock()
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var calls []string
	w := newWatcher()
	tab, err := Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnPointerLock: func(on bool, origin string) {
			mu.Lock()
			defer mu.Unlock()
			if on {
				calls = append(calls, "lock "+origin)
			} else {
				calls = append(calls, "unlock")
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	title := func(what string, want string) {
		t.Helper()
		w.until(t, what, func(s proto.State, _ *image.RGBA) bool { return s.Title == want })
	}
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	click(tab, 80, 50)
	title("the lock", "locked")
	for range 3 {
		tab.SendInput(platform.MouseEvent{X: 80, Y: 50, Kind: platform.MouseMove, DX: 5})
	}
	time.Sleep(100 * time.Millisecond)
	tab.SetPointerLockState(false) // Escape in the browser
	title("the unlock", "unlocked 15")
	mu.Lock()
	if len(calls) != 1 || calls[0] != "lock "+srv.URL {
		t.Fatalf("calls %q", calls)
	}
	mu.Unlock()

	tab.Navigate(srv.URL + "/#nogesture")
	tab.Navigate(srv.URL + "/2#nogesture")
	title("refused", "lock error")
	click(tab, 80, 50)
	title("the lock", "locked")
	tab.Navigate(srv.URL + "/3")
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n, last := len(calls), calls[len(calls)-1]
		mu.Unlock()
		if n == 3 && last == "unlock" {
			break
		}
		if time.Now().After(deadline) {
			mu.Lock()
			t.Fatalf("a new document kept the lock: %q", calls)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
