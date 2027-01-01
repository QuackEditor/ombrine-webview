package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/platform"
)

// withdrawn is a page whose lock and fullscreen grants were withdrawn
// before the UI acted on them (a tab process's, after Escape).
type withdrawn struct{ Page }

func (withdrawn) PointerLockWanted(string) bool { return false }
func (withdrawn) FullscreenWanted(string) bool  { return false }
func (withdrawn) WithdrawPendingGrants(bool)    {}

// A lock or fullscreen grant queued for the UI is not acted on once the
// page withdrew it.
func TestQueuedGrantWithdrawn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>ready</title><body style="margin:0">
<button style="width:200px;height:40px" onclick="document.body.requestPointerLock()">lock</button>
<script>document.onpointerlockchange = () => {
  document.title = document.pointerLockElement ? 'locked' : 'unlocked';
};</script>`))
	}))
	t.Cleanup(srv.Close)
	h, lw := startLockUI(t, srv.URL)
	h.waitTitle("ready")
	var full bool
	h.call(func() {
		tb := h.b.cur()
		real := tb.page
		tb.page = withdrawn{real}
		h.b.pagePointerLock(tb, true, "https://a.example")
		h.b.pageFullscreen(tb, true, "https://a.example")
		full = h.b.fullscreen
		tb.page = real
	})
	if lw.isLocked() || full {
		t.Fatalf("locked %v, fullscreen %v", lw.isLocked(), full)
	}
	if remoteTabsEnabled(false) {
		checkRemoteGrantWithdrawal(t, h, lw, srv.URL)
	}
	h.clickAt(50, int(chromeH)+20)
	h.waitTitle("locked")
	waitUntil(t, "the grab", lw.isLocked)
}

func checkRemoteGrantWithdrawal(t *testing.T, h *uiHarness, lw *lockWin, origin string) {
	t.Helper()
	var queued, wantedAfterEscape bool
	h.call(func() {
		b := h.b
		p, ok := b.cur().page.(*remotePage)
		if !ok {
			return
		}
		b.runUserQ()
		// Keep the UI in this call while the host handles the click and
		// queues its grant. Escape then runs before the queued callback.
		x, y := 50, b.ch+20
		b.handle(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseMove})
		b.handle(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
		b.handle(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseUp, Button: platform.ButtonLeft})
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			b.userMu.Lock()
			hasCallback := len(b.userQ) > 0
			b.userMu.Unlock()
			if hasCallback && p.PointerLockWanted(origin) {
				queued = true
				break
			}
		}
		if queued {
			b.handle(platform.KeyEvent{Key: "Escape", Down: true})
			b.handle(platform.KeyEvent{Key: "Escape"})
			wantedAfterEscape = p.PointerLockWanted(origin)
			b.runUserQ()
		}
	})
	if !queued || wantedAfterEscape {
		t.Fatalf("grant queued: %v, still wanted after Escape: %v", queued, wantedAfterEscape)
	}
	h.waitTitle("unlocked")
	lw.mu.Lock()
	calls := lw.calls
	lw.mu.Unlock()
	if calls != 0 {
		t.Fatalf("window received %d pointer lock calls for the withdrawn grant", calls)
	}
}

// pending is a page with a grant on its way to the UI; Escape withdraws
// it (as a tab process's page does).
type pending struct {
	Page
	lock, full bool
}

func (p *pending) PointerLockWanted(string) bool { return p.lock }
func (p *pending) FullscreenWanted(string) bool  { return p.full }
func (p *pending) WithdrawPendingGrants(full bool) {
	p.lock = false
	p.full = p.full && !full
}

// Escape before the UI acts on a queued grant withdraws it.
func TestEscapeWithdrawsQueuedGrant(t *testing.T) {
	h, lw := startLockUI(t, "about:blank")
	var full bool
	h.call(func() {
		tb := h.b.cur()
		real := tb.page
		pg := &pending{Page: real, lock: true, full: true}
		tb.page = pg
		h.b.handle(platform.KeyEvent{Key: "Escape", Down: true})
		h.b.handle(platform.KeyEvent{Key: "Escape"})
		h.b.pagePointerLock(tb, true, "https://a.example")
		h.b.pageFullscreen(tb, true, "https://a.example")
		full = h.b.fullscreen
		tb.page = real
	})
	if lw.isLocked() || full {
		t.Fatalf("locked %v, fullscreen %v", lw.isLocked(), full)
	}
}

// fullLock is a page in both fullscreen and Pointer Lock (as a tab
// process's page keeps them).
type fullLock struct {
	Page
	lock, full bool
}

func (f *fullLock) PointerLockWanted(string) bool { return f.lock }
func (f *fullLock) FullscreenWanted(string) bool  { return f.full }
func (f *fullLock) WithdrawPendingGrants(full bool) {
	f.lock = false
	f.full = f.full && !full
}
func (f *fullLock) SetPointerLockState(on bool) { f.lock = f.lock && on }
func (f *fullLock) SetFullscreenState(on bool)  { f.full = on }

// With both on, the first Escape releases the lock only: the window and
// the page stay fullscreen together; the second leaves fullscreen.
func TestEscapeLockThenFullscreen(t *testing.T) {
	h, lw := startLockUI(t, "about:blank")
	var win1, page1, win2, page2 bool
	h.call(func() {
		tb := h.b.cur()
		real := tb.page
		pg := &fullLock{Page: real, lock: true, full: true}
		tb.page = pg
		h.b.pageFullscreen(tb, true, "https://a.example")
		h.b.pagePointerLock(tb, true, "https://a.example")
		esc := func() {
			h.b.handle(platform.KeyEvent{Key: "Escape", Down: true})
			h.b.handle(platform.KeyEvent{Key: "Escape"})
		}
		esc()
		win1, page1 = h.b.fullscreen, pg.full
		esc()
		win2, page2 = h.b.fullscreen, pg.full
		tb.page = real
	})
	if lw.isLocked() || !win1 || !page1 || win2 || page2 {
		t.Fatalf("locked %v; after one Escape window %v page %v; after two window %v page %v", lw.isLocked(), win1, page1, win2, page2)
	}
}
