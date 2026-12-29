//go:build (linux && !android && !nogpu) || (windows && !nogpu) || (darwin && !ios && !nogpu)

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

// A click asks for notifications: the browser prompts for the recorded
// origin and stores the answer; the page's notification is shown with
// that origin and its click reaches the page. A new document gets the
// stored decision.
func TestTabNotifications(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0">
<button id=b style="display:block;width:300px;height:100px">ask</button>
<script>
document.title = "state " + Notification.permission
document.onmousedown = e => { if (e.clientY > 120) document.title = "now " + Notification.permission }
b.onclick = () => Notification.requestPermission().then(s => {
  document.title = "perm " + s
  if (s != "granted") return
  const n = new Notification("Hello\u202e", {body: "the body", tag: "x"})
  n.onshow = () => document.title = "shown"
  n.onclick = () => document.title = "clicked"
})
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var asked []proto.PermRequest
	stored := uint8(proto.DecisionAsk)
	shown := make(chan Notification, 4)
	var events func(uint8)
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnPermission: func(q proto.PermRequest, _ <-chan struct{}) proto.PermResult {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, q)
			stored = proto.DecisionAllow
			return proto.PermResult{Allow: true}
		},
		PermState: func(string) proto.PermState {
			mu.Lock()
			defer mu.Unlock()
			return proto.PermState{Notifications: stored}
		},
		OnNotify: func(n Notification, ev func(uint8)) {
			mu.Lock()
			events = ev
			mu.Unlock()
			shown <- n
			ev(proto.NotifyShown)
		},
		OnNotifyClose: func(uint64) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "state default" && img != nil })
	click(tab, 100, 50)
	var n Notification
	select {
	case n = <-shown:
	case <-time.After(10 * time.Second):
		mu.Lock()
		t.Fatalf("no notification; asked %+v", asked)
	}
	mu.Lock()
	if len(asked) != 1 || asked[0].Origin != srv.URL || asked[0].Kind != proto.PermNotifications {
		t.Fatalf("asked %+v", asked)
	}
	ev := events
	mu.Unlock()
	if n.Origin != srv.URL || n.Title != "Hello" || n.Body != "the body" || n.ID < notifyIDBase {
		t.Fatalf("notification %+v", n)
	}
	w.until(t, "shown", func(s proto.State, _ *image.RGBA) bool { return s.Title == "shown" })
	ev(proto.NotifyClicked)
	w.until(t, "clicked", func(s proto.State, _ *image.RGBA) bool { return s.Title == "clicked" })

	tab.Navigate(srv.URL + "/again")
	w.until(t, "the stored decision", func(s proto.State, _ *image.RGBA) bool { return s.Title == "state granted" })

	// Blocked in Settings: the open page learns it.
	mu.Lock()
	stored = proto.DecisionBlock
	mu.Unlock()
	tab.RefreshPermissions()
	time.Sleep(200 * time.Millisecond)
	click(tab, 100, 150)
	w.until(t, "the new decision", func(s proto.State, _ *image.RGBA) bool { return s.Title == "now denied" })
}

// An inline script reads its site's decision at once: the tab has it
// with the document (it follows the response head), on every commit.
func TestTabPermStateAtLoad(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>x</title><script>document.title = "p " + Notification.permission + " " + location.pathname</script>`))
	}))
	defer srv.Close()
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	w := newWatcher()
	tab, err := Start(Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		PermState: func(string) proto.PermState { return proto.PermState{Notifications: proto.DecisionAllow} },
		OnNotify:  func(Notification, func(uint8)) {}, OnNotifyClose: func(uint64) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	for i := range 20 {
		base := srv.URL
		if i%2 == 1 {
			base = other
		}
		path := fmt.Sprintf("/n%d", i)
		tab.Navigate(base + path)
		w.until(t, path, func(s proto.State, _ *image.RGBA) bool { return strings.HasSuffix(s.Title, " "+path) })
		w.mu.Lock()
		got := w.state.Title
		w.mu.Unlock()
		if got != "p granted "+path {
			t.Fatalf("load %d: %q", i, got)
		}
	}
}
