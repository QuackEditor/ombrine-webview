package ui

import (
	"testing"

	"browser/platform"
)

// withdrawn is a page whose lock and fullscreen grants were withdrawn
// before the UI acted on them (a tab process's, after Escape).
type withdrawn struct{ Page }

func (withdrawn) PointerLockWanted(string) bool    { return false }
func (withdrawn) FullscreenWanted(string) bool     { return false }
func (withdrawn) WithdrawPendingGrants(bool, bool) {}

// A lock or fullscreen grant queued for the UI is not acted on once the
// page withdrew it.
func TestQueuedGrantWithdrawn(t *testing.T) {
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
func (p *pending) WithdrawPendingGrants(lock, full bool) {
	p.lock = p.lock && !lock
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
