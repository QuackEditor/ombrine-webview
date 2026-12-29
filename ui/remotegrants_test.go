package ui

import (
	"testing"
)

// withdrawn is a page whose lock and fullscreen grants were withdrawn
// before the UI acted on them (a tab process's, after Escape).
type withdrawn struct{ Page }

func (withdrawn) PointerLockWanted(string) bool { return false }
func (withdrawn) FullscreenWanted(string) bool  { return false }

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
