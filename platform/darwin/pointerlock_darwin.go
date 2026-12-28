//go:build darwin && !ios

package darwin

import (
	"errors"

	"browser/platform/internal/ptypes"
)

// Pointer lock (ptypes.PointerLocker): CGAssociateMouseAndMouseCursorPosition
// (false) freezes the cursor while the mouse still sends mouseMoved:
// events, whose deltaX/deltaY (points, y down) are the motion. The cursor
// is hidden (applyCursor). The association is app-wide, so focus loss and
// closing the window end the lock here as well.

// pointerLock is the lock state (main thread only).
type pointerLock struct {
	on     bool
	px, py int // last pointer position (view device pixels)
	x, y   int // where the pointer was locked
}

// isKeyWindow reports whether w has the focus (a variable for tests: a
// test binary started over ssh cannot become the active app).
var isKeyWindow = func(w *Window) bool { return msgBool(w.nswin, "isKeyWindow") }

// LockPointer implements ptypes.PointerLocker.
func (w *Window) LockPointer(on bool) error {
	var err error
	if e := mainSync(func() {
		if on {
			err = w.lockPointer()
		} else {
			w.unlockPointer()
		}
	}); e != nil {
		return e
	}
	return err
}

func (w *Window) lockPointer() error {
	if w.plock.on {
		return nil
	}
	if cgAssociateMouseAndCursor == nil || w.view == 0 {
		return errors.New("darwin: pointer lock unavailable")
	}
	if !isKeyWindow(w) {
		return errors.New("darwin: pointer lock without the focus")
	}
	if cgAssociateMouseAndCursor(0) != 0 {
		return errors.New("darwin: CGAssociateMouseAndMouseCursorPosition failed")
	}
	w.plock.on, w.plock.x, w.plock.y = true, w.plock.px, w.plock.py
	w.applyCursor()
	return nil
}

func (w *Window) unlockPointer() {
	if !w.plock.on {
		return
	}
	w.plock.on = false
	if cgAssociateMouseAndCursor != nil {
		cgAssociateMouseAndCursor(1)
	}
	w.applyCursor()
}

// lockedMove turns a mouse move into relative motion at the lock
// position while locked; false if not locked.
func (w *Window) lockedMove(ev uintptr) bool {
	if !w.plock.on {
		return false
	}
	w.mu.Lock()
	s := w.scale
	w.mu.Unlock()
	dx, dy := msgF64(ev, "deltaX")*s, msgF64(ev, "deltaY")*s
	if dx != dx || dy != dy || dx == 0 && dy == 0 { // NaN or no motion
		return true
	}
	w.q.push(ptypes.MouseEvent{X: w.plock.x, Y: w.plock.y, DX: dx, DY: dy, Buttons: w.buttons,
		Mods: ModsFromFlags(eventFlags(ev)), Kind: ptypes.MouseMove})
	return true
}

var _ ptypes.PointerLocker = (*Window)(nil)
