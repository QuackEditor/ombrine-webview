//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

func ack(t *testing.T, ch <-chan proto.TouchAck) proto.TouchAck {
	t.Helper()
	select {
	case a := <-ch:
		return a
	case <-time.After(30 * time.Second):
		t.Fatal("no touch answer")
		return proto.TouchAck{}
	}
}

func finger(phase platform.TouchPhase, x, y float64) platform.TouchEvent {
	ch := 0
	if phase == platform.TouchMove || phase == platform.TouchCancel {
		ch = -1
	}
	return platform.TouchEvent{Phase: phase, Changed: ch, Time: time.Now().UnixMilli(),
		Points: []platform.TouchPoint{{ID: 0, X: x, Y: y, Pressure: 1}}}
}

// Touch input reaches a page in a tab process: the page's answers
// (preventDefault, touch-action), a tap's click, a pan's scroll, and a
// tap counts as a user activation in the browser; the page sees a touch
// screen.
func TestTabTouch(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0;height:5000px">
<div id=box style="height:100px;background:#ccc"></div>
<div style="height:100px;touch-action:pan-x"></div>
<script>
box.addEventListener("touchstart", e => e.preventDefault(), {passive: false})
document.addEventListener("click", e => { document.title = "tapped " + e.clientY })
onscroll = () => { document.title = "scrolled " + (scrollY > 0) }
document.title = "ready " + navigator.maxTouchPoints + " " + matchMedia("(pointer: coarse)").matches
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, MaxTouchPoints: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	// the page knows it is on a touch screen
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "ready 5 true" && img != nil })

	if a := ack(t, tab.SendTouch(finger(platform.TouchStart, 20, 50), false)); !a.Prevented || a.Dropped {
		t.Errorf("touchstart on the cancelling box: %+v, want prevented", a)
	}
	ack(t, tab.SendTouch(finger(platform.TouchEnd, 20, 50), false))
	if a := ack(t, tab.SendTouch(finger(platform.TouchStart, 20, 150), false)); a.Prevented || a.Allow&3 != 1 {
		t.Errorf("touchstart on touch-action: pan-x: %+v, want allowed, pan x only", a)
	}
	ack(t, tab.SendTouch(finger(platform.TouchEnd, 20, 150), false))

	before := tab.lastActivation()
	tab.SendTouch(finger(platform.TouchStart, 20, 250), false)
	tab.SendTouch(finger(platform.TouchEnd, 20, 250), false)
	tab.Tap(20, 250, 0)
	w.until(t, "the tap's click", func(s proto.State, _ *image.RGBA) bool { return s.Title == "tapped 250" })
	if !tab.lastActivation().After(before) {
		t.Error("a tap is no user activation for the browser")
	}

	release := tab.HoldTouchScroll()
	for range 5 {
		tab.TouchScroll(20, 250, 0, 60)
	}
	release()
	w.until(t, "the pan's scroll", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "scrolled true") })
}

// Touches the tab never answers (its page is stuck in a touch handler)
// are answered Dropped once the tab ends, and later ones at once: no
// caller waits forever.
func TestTabTouchUnansweredOnExit(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;height:500px"><script>
document.addEventListener("touchstart", () => { document.title = "stuck"; for (;;) {} }, {passive: false})
document.title = "ready"
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	var chans []<-chan proto.TouchAck
	chans = append(chans, tab.SendTouch(finger(platform.TouchStart, 20, 50), false))
	for range 5 {
		chans = append(chans, tab.SendTouch(finger(platform.TouchMove, 20, 60), false))
	}
	select {
	case a := <-chans[0]:
		t.Fatalf("answered from a stuck page: %+v", a)
	case <-time.After(300 * time.Millisecond):
	}
	tab.Kill()
	for i, ch := range chans {
		if a := ack(t, ch); !a.Dropped {
			t.Errorf("touch %d after the tab ended: %+v, want dropped", i, a)
		}
	}
	if a := ack(t, tab.SendTouch(finger(platform.TouchEnd, 20, 60), false)); !a.Dropped {
		t.Errorf("touch after the end: %+v", a)
	}
}

// A mobile-viewport page in a tab process: laid out 980 CSS px wide,
// pinch and double-tap zoom change its scale, which the browser learns.
func TestTabPinchZoom(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;height:3000px"><script>
const show = () => { document.title = innerWidth + " " + Math.round(visualViewport.scale * 100) }
visualViewport.onresize = show
show()
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 490, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		MaxTouchPoints: 5, MobileViewport: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	// 490 device px for 980 CSS px: half scale, the minimum
	w.until(t, "the mobile layout", func(s proto.State, _ *image.RGBA) bool {
		return s.Title == "980 50" && s.Scale == 0.5 && s.MinScale == 0.5 && s.MaxScale > 1
	})
	tab.PinchZoom(1.5, 245, 150)
	tab.PinchZoom(4.0/3, 245, 150) // 2× in all
	tab.PinchEnd()
	w.until(t, "the pinch", func(s proto.State, _ *image.RGBA) bool { return s.Title == "490 100" && s.Scale == 1 })
	tab.DoubleTapZoom(100, 100) // above the minimum: back out to it
	w.until(t, "the double tap", func(s proto.State, _ *image.RGBA) bool { return s.Title == "980 50" && s.Scale == 0.5 })
}
