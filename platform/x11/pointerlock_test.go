package x11

import (
	"io"
	"net"
	"testing"
)

// lockedTestWindow is a locked window on a connection whose requests go
// nowhere, to replay event/request interleavings (no X server).
func lockedTestWindow(t *testing.T) *Window {
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { io.Copy(io.Discard, b); close(done) }()
	t.Cleanup(func() { a.Close(); b.Close(); <-done })
	return &Window{w: 800, h: 600, c: &conn{nc: a, maxReqLen: 65535}, plock: pointerLock{on: true, last: [2]int{60, 60}}}
}

// TestPointerLockOneWarpInFlight: while a warp is pending, motion events
// generated before it (even at the edge) start no second warp, and the
// warp's own event is no motion (rev-pl2 finding 1).
func TestPointerLockOneWarpInFlight(t *testing.T) {
	w := lockedTestWindow(t)
	w.plock.mu.Lock()
	w.warpToMiddleLocked() // the initial warp of LockPointer
	w.plock.mu.Unlock()
	first := uint16(w.c.seq)
	if dx, dy, _, _, _ := w.lockedMotion(790, 590, first-1); dx != 730 || dy != 530 {
		t.Fatalf("pre-warp motion %d,%d, want 730,530", dx, dy)
	}
	if uint16(w.c.seq) != first {
		t.Fatal("a second warp was sent while one was pending")
	}
	if dx, dy, _, _, _ := w.lockedMotion(400, 300, first); dx != 0 || dy != 0 {
		t.Fatalf("the warp itself moved %d,%d", dx, dy)
	}
}

// TestPointerLockResizeDuringWarp: a resize handled before the warp's
// event does not move the origin (rev-pl2 finding 2).
func TestPointerLockResizeDuringWarp(t *testing.T) {
	w := lockedTestWindow(t)
	w.plock.mu.Lock()
	w.warpToMiddleLocked()
	w.plock.mu.Unlock()
	seq := uint16(w.c.seq)
	w.w, w.h = 1000, 700
	if dx, dy, _, _, _ := w.lockedMotion(400, 300, seq); dx != 0 || dy != 0 {
		t.Fatalf("the warp to the old middle moved %d,%d", dx, dy)
	}
}
