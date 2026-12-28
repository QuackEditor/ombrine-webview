package x11

import (
	"errors"
	"fmt"
	"sync"

	"browser/platform/internal/ptypes"
)

// Pointer lock (ptypes.PointerLocker) with core requests only, so it works
// on every server: an active pointer grab confined to the window with the
// invisible cursor, and the pointer warped back to the middle of the
// window whenever it strays, so it never reaches an edge. Relative motion
// is the change of position between motion events.
//
// A warp moves the origin: motion events generated before the server
// handled the warp still report positions from before it. Every X event
// carries the sequence number of the last request the server processed,
// so events older than the warp (sequence < the warp's) are measured
// from the previous position and newer ones from the middle. Motion
// coalescing (conn.pushEvent) never merges events across a sequence
// change, so no motion is lost at a warp.

const (
	opGrabPointer   = 26
	opUngrabPointer = 27
)

type pointerLock struct {
	mu      sync.Mutex
	on      bool
	px, py  int    // last pointer position seen (window coordinates)
	lx, ly  int    // where the pointer was locked (and goes back to)
	last    [2]int // previous position, in the frame of the current origin
	warping bool   // a warp is in flight (at most one)
	warpSeq uint16 // its sequence number
	warpTo  [2]int // and its destination
}

// LockPointer implements ptypes.PointerLocker.
func (w *Window) LockPointer(on bool) error {
	if !on {
		return w.unlockPointer()
	}
	pl := &w.plock
	pl.mu.Lock()
	already := pl.on
	pl.mu.Unlock()
	if already {
		return nil
	}
	// never from the background: the focus is ours (or follows the
	// pointer, without a window manager)
	if rep, err := w.c.roundTrip(newReq(opGetInputFocus, 0, 0)); err != nil {
		return err
	} else if len(rep) < 12 {
		return errors.New("x11: short GetInputFocus reply")
	} else if f := le.Uint32(rep[8:]); f != w.id && f != 1 /* PointerRoot */ {
		return errors.New("x11: pointer lock without the focus")
	}
	cur, err := w.cursorID(ptypes.CursorNone)
	if err != nil {
		return err
	}
	const evMask = 1<<2 | 1<<3 | 1<<6 // ButtonPress, ButtonRelease, PointerMotion
	r := newReq(opGrabPointer, 1 /* owner_events */, 20).u32(w.id).u16(evMask).
		u8(1 /* Asynchronous */).u8(1 /* Asynchronous */).u32(w.id /* confine_to */).u32(cur).u32(0 /* CurrentTime */)
	rep, err := w.c.roundTrip(r)
	if err != nil {
		return err
	}
	if len(rep) < 2 {
		return errors.New("x11: short GrabPointer reply")
	}
	if st := rep[1]; st != 0 {
		return fmt.Errorf("x11: GrabPointer failed (status %d)", st)
	}
	pl.mu.Lock()
	pl.on = true
	pl.lx, pl.ly = pl.px, pl.py
	pl.last = [2]int{pl.px, pl.py}
	w.warpToMiddleLocked() // before any locked motion is handled
	pl.mu.Unlock()
	return nil
}

// unlockPointer ends the grab and puts the pointer back where it was.
func (w *Window) unlockPointer() error {
	pl := &w.plock
	pl.mu.Lock()
	if !pl.on {
		pl.mu.Unlock()
		return nil
	}
	pl.on, pl.warping = false, false
	lx, ly := pl.lx, pl.ly
	pl.mu.Unlock()
	w.c.sendVoid(newReq(opWarpPointer, 0, 20).u32(0).u32(w.id).i16(0).i16(0).u16(0).u16(0).i16(int16(lx)).i16(int16(ly)))
	return w.c.sendVoid(newReq(opUngrabPointer, 0, 4).u32(0 /* CurrentTime */))
}

// warpToMiddleLocked moves the pointer to the middle of the window and
// records the warp's sequence number and destination (a resize before
// its event arrives does not move the origin). plock.mu is held, which
// keeps a single warp in flight; the lock order is plock.mu, then the
// connection's.
func (w *Window) warpToMiddleLocked() {
	ww, wh := w.Size()
	pl := &w.plock
	mx, my := ww/2, wh/2
	r := newReq(opWarpPointer, 0, 20).u32(0).u32(w.id).i16(0).i16(0).u16(0).u16(0).i16(int16(mx)).i16(int16(my))
	w.c.sendVoidHook(r, func(seq uint64) {
		pl.warping, pl.warpSeq, pl.warpTo = true, uint16(seq), [2]int{mx, my}
	})
}

// lockedMotion turns a MotionNotify at (x, y) with sequence number seq
// into relative motion while the pointer is locked; ok is false when it is
// not locked (the event is then an ordinary move). Event goroutine.
func (w *Window) lockedMotion(x, y int, seq uint16) (dx, dy int, lx, ly int, ok bool) {
	pl := &w.plock
	pl.mu.Lock()
	pl.px, pl.py = x, y
	if !pl.on {
		pl.mu.Unlock()
		return 0, 0, 0, 0, false
	}
	ww, wh := w.Size()
	mx, my := ww/2, wh/2
	if pl.warping && int16(seq-pl.warpSeq) >= 0 {
		pl.warping = false
		pl.last = pl.warpTo // the server has warped: positions are from there now
	}
	dx, dy = x-pl.last[0], y-pl.last[1]
	pl.last = [2]int{x, y}
	if !pl.warping && (abs(x-mx) > ww/4 || abs(y-my) > wh/4) {
		w.warpToMiddleLocked()
	}
	lx, ly = pl.lx, pl.ly
	pl.mu.Unlock()
	return dx, dy, lx, ly, true
}

// notePointer records the pointer position from a non-motion event.
func (w *Window) notePointer(x, y int) {
	w.plock.mu.Lock()
	if !w.plock.on {
		w.plock.px, w.plock.py = x, y
	}
	w.plock.mu.Unlock()
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

var _ ptypes.PointerLocker = (*Window)(nil)
