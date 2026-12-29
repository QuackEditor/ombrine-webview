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
// tap counts as a user activation in the browser.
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
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "ready" && img != nil })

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
