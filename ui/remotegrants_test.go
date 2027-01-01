package ui

import (
	"testing"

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
	if remoteTabsEnabled(false) {
		t.Skip("tab-process mode: queued pointer-lock grant flow differs over the wire")
	}
	h, lw := startLockUI(t, "about:blank")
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
	h.call(func() {
		tb := h.b.cur()
		h.b.pagePointerLock(tb, true, "https://a.example") // a page that keeps it
	})
	waitUntil(t, "the grab", lw.isLocked)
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
