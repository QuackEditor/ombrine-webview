package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/platform"
	"browser/platform/headless"
)

// lockWin is a headless window that can lock the pointer.
type lockWin struct {
	*headless.Window
	mu     sync.Mutex
	locked bool
	calls  int
}

func (w *lockWin) LockPointer(on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.locked = on
	w.calls++
	return nil
}

func (w *lockWin) isLocked() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.locked }

// startLockUI is startUI with a window that can lock the pointer.
func startLockUI(t *testing.T, home string) (*uiHarness, *lockWin) {
	t.Helper()
	lw := &lockWin{Window: headless.New(800, 600)}
	h := &uiHarness{t: t, win: lw.Window, done: make(chan error, 1)}
	started := make(chan *Browser, 1)
	go func() {
		h.done <- run(Config{Window: lw, Home: home, Width: 800, Height: 530, Scripting: true, Quiet: true},
			func(b *Browser) { started <- b })
	}()
	h.b = <-started
	t.Cleanup(h.quit)
	return h, lw
}

// TestUIPointerLock: a click locks the pointer (grab, notice naming the
// site); locked moves reach the page wherever the pointer is, with their
// relative motion; Escape unlocks and never reaches the page; focus loss
// and a tab switch unlock too.
func TestUIPointerLock(t *testing.T) {
	old := pointerLockNoticeDuration
	pointerLockNoticeDuration = 600 * time.Millisecond
	t.Cleanup(func() { pointerLockNoticeDuration = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>pl</title><body style="margin:0;height:400px">
<button id=b style="width:200px;height:40px" onclick="document.body.requestPointerLock()">lock</button>
<script>
var esc = false;
addEventListener('keydown', e => { if (e.key === 'Escape') esc = true; });
document.onpointerlockchange = () => { document.title = (document.pointerLockElement ? 'locked' : 'unlocked') + (esc ? ' esc' : ''); };
document.body.addEventListener('mousemove', e => { if (document.pointerLockElement) document.title = 'move ' + e.movementX + ' ' + e.movementY; });
</script>`)
	}))
	defer srv.Close()
	h, lw := startLockUI(t, srv.URL+"/")
	h.waitTitle("pl")
	lock := func() {
		h.t.Helper()
		h.clickAt(50, int(chromeH)+20)
		h.waitTitle("locked")
		waitUntil(t, "window grab", lw.isLocked)
	}
	lock()
	var text string
	h.call(func() { text = h.b.pl.noticeText })
	host := strings.TrimPrefix(srv.URL, "http://")
	if text != host+" has hidden your cursor. Press Esc to show your cursor" {
		t.Errorf("notice %q", text)
	}
	// a locked move over the chrome still goes to the page
	h.win.Inject(platform.MouseEvent{X: 300, Y: 5, Kind: platform.MouseMove, DX: 7, DY: -3})
	h.waitTitle("move 7 -3")

	// Escape: unlocked, the page never saw it
	h.key("Escape", "", 0)
	h.waitTitle("unlocked")
	waitUntil(t, "window ungrab", func() bool { return !lw.isLocked() })
	lock() // title "locked" without " esc": the keydown stayed in the browser

	// focus loss
	h.win.Inject(platform.FocusEvent{Focused: false})
	h.waitTitle("unlocked")
	waitUntil(t, "ungrab on blur", func() bool { return !lw.isLocked() })
	h.win.Inject(platform.FocusEvent{Focused: true})
	lock()

	// the window system ends the lock (a Wayland compositor)
	h.win.Inject(platform.PointerUnlockEvent{})
	h.waitTitle("unlocked")
	waitUntil(t, "ungrab on PointerUnlockEvent", func() bool { return !lw.isLocked() })
	lock()

	// a tab switch
	h.key("t", "t", accelMod())
	waitUntil(t, "ungrab on tab switch", func() bool { return !lw.isLocked() })
	h.call(func() {
		if h.b.pl.t != nil {
			t.Error("lock still held after a tab switch")
		}
	})
}

// TestUIPointerLockEscapeRepeat: holding Escape to leave the lock sends
// none of its auto-repeats or its release to the page.
func TestUIPointerLockEscapeRepeat(t *testing.T) {
	w := &lockWin{Window: headless.New(800, 600), locked: true}
	tb := &tab{}
	b := &Browser{win: w, tabs: []*tab{tb}, active: 0}
	b.pl.t = tb
	for i, k := range []platform.KeyEvent{{Key: "Escape", Down: true}, {Key: "Escape", Down: true, Repeat: true},
		{Key: "Escape", Down: true, Repeat: true}, {Key: "Escape"}} {
		if !b.pointerLockEvent(k) {
			t.Fatalf("Escape event %d reached the page", i)
		}
	}
	if w.isLocked() {
		t.Error("window still grabbed after Escape")
	}
	if b.pointerLockEvent(platform.KeyEvent{Key: "Escape", Down: true}) {
		t.Error("the next Escape was swallowed")
	}
}

// TestUIPointerLockUnlockNotDropped: an unlock from the engine reaches the
// UI even when page updates have filled its queue.
func TestUIPointerLockUnlockNotDropped(t *testing.T) {
	w := &lockWin{Window: headless.New(800, 600), locked: true}
	tb := &tab{}
	b := &Browser{win: w, tabs: []*tab{tb}, active: 0, ui: make(chan func(), 16), wake: make(chan struct{}, 1)}
	tb.x.host.Store(b)
	b.pl.t = tb
	for i := 0; i < cap(b.ui); i++ {
		b.ui <- func() {}
	}
	b.pointerLockHook(tb)(false, "https://example.test")
	for len(b.ui) > 0 {
		(<-b.ui)()
	}
	b.runUserQ()
	if w.isLocked() || b.pl.t != nil {
		t.Fatal("the engine's unlock was lost: the window stays grabbed")
	}
}

// TestUIPointerLockNotInBackground: a request made by a timer after the
// window lost the focus (within the click's activation) is refused; the
// window never locks the pointer.
func TestUIPointerLockNotInBackground(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>pl</title><body style="margin:0;height:400px">
<button id=b style="width:200px;height:40px" onclick="setTimeout(() => document.body.requestPointerLock().catch(() => {}), 300)">lock</button>
<script>
document.onpointerlockchange = () => { document.title = document.pointerLockElement ? 'locked' : 'unlocked'; };
document.onpointerlockerror = () => { document.title = 'error'; };
</script>`)
	}))
	defer srv.Close()
	h, lw := startLockUI(t, srv.URL+"/")
	h.waitTitle("pl")
	h.clickAt(50, int(chromeH)+20)
	h.win.Inject(platform.FocusEvent{Focused: false})
	waitUntil(t, "the request refused", func() bool { _, ti, _ := h.shown(); return ti == "unlocked" || ti == "error" })
	lw.mu.Lock()
	calls := lw.calls
	lw.mu.Unlock()
	if calls != 0 || lw.isLocked() {
		t.Errorf("the window was asked to lock the pointer in the background (%d calls)", calls)
	}
}
