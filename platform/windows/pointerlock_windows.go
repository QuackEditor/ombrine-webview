package windows

import (
	"errors"
	"unsafe"

	"browser/platform/internal/ptypes"
)

// Pointer lock (ptypes.PointerLocker): raw input (WM_INPUT) gives the
// mouse's own motion, with no warping; ClipCursor keeps the hidden
// pointer inside the client area so clicks stay in the window. Focus loss
// and the window's destruction end the lock here (ClipCursor outlives
// the window otherwise); the browser then sees the FocusEvent.

var (
	procClipCursor              = user32.NewProc("ClipCursor")
	procSetCursorPos            = user32.NewProc("SetCursorPos")
	procRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32.NewProc("GetRawInputData")
)

const (
	wmInput      = 0x00FF
	ridInput     = 0x10000003
	ridevRemove  = 0x00000001
	hidUsagePage = 0x01 // generic desktop
	hidUsageMous = 0x02 // mouse
	smCxScreen   = 0
	smCyScreen   = 1
	smCxVirtual  = 78
	smCyVirtual  = 79
)

type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

// pointerLock is the lock state (window thread only).
type pointerLock struct {
	on     bool
	at     point // client position where the pointer was locked
	absSet bool  // absolute devices (remote desktop, tablets): last position
	absX   int32
	absY   int32
}

// LockPointer implements ptypes.PointerLocker.
func (w *Window) LockPointer(on bool) error {
	var err error
	if e := w.call(func() {
		if on {
			err = w.lockPointer()
		} else {
			w.unlockPointer()
		}
	}); e != nil {
		// the call timed out but its function may still run: an unlock
		// queued behind it leaves the window unlocked either way
		w.do(w.unlockPointer)
		return e
	}
	return err
}

func (w *Window) lockPointer() error {
	if w.plock.on {
		return nil
	}
	if !w.focused {
		return errors.New("windows: pointer lock without the focus")
	}
	rid := rawInputDevice{UsagePage: hidUsagePage, Usage: hidUsageMous, Target: w.hwnd}
	if r, _, err := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid)); r == 0 {
		return errors.New("windows: RegisterRawInputDevices: " + err.Error())
	}
	w.plock = pointerLock{on: true, at: point{int32(w.lastPt.X), int32(w.lastPt.Y)}}
	w.clipToClient()
	procSetCursor.Call(0)
	return nil
}

func (w *Window) unlockPointer() {
	if !w.plock.on {
		return
	}
	w.plock.on = false
	rid := rawInputDevice{UsagePage: hidUsagePage, Usage: hidUsageMous, Flags: ridevRemove}
	procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid))
	procClipCursor.Call(0)
	pt := w.plock.at
	if w.hwnd != 0 {
		if ok, _, _ := procClientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&pt))); ok != 0 {
			procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
		}
	}
	if w.inside {
		w.applyCursor()
	}
}

// clipToClient confines the pointer to the client area (screen
// coordinates), again after a move or resize.
func (w *Window) clipToClient() {
	var r rect
	if ok, _, _ := procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	tl, br := point{r.Left, r.Top}, point{r.Right, r.Bottom}
	procClientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&tl)))
	procClientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&br)))
	cr := rect{tl.X, tl.Y, br.X, br.Y}
	procClipCursor.Call(uintptr(unsafe.Pointer(&cr)))
}

// onRawInput turns a mouse WM_INPUT into relative motion while locked.
func (w *Window) onRawInput(lp uintptr) {
	if !w.plock.on {
		return
	}
	ptr := int(unsafe.Sizeof(uintptr(0)))
	hdr := uint32(rawInputHeaderSize(ptr))
	var buf [128]byte
	size := uint32(len(buf))
	n, _, _ := procGetRawInputData.Call(lp, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), uintptr(hdr))
	if int32(n) <= 0 || n > uintptr(len(buf)) {
		return
	}
	flags, x, y, ok := parseRawMouse(buf[:n], ptr)
	if !ok {
		return
	}
	var dx, dy float64
	if flags&mouseMoveAbsolute != 0 {
		cx, cy := smCxScreen, smCyScreen
		if flags&mouseVirtualDesktop != 0 {
			cx, cy = smCxVirtual, smCyVirtual
		}
		if w.plock.absSet {
			sw, _, _ := procGetSystemMetrics.Call(uintptr(cx))
			sh, _, _ := procGetSystemMetrics.Call(uintptr(cy))
			dx, dy = absDelta(w.plock.absX, x, int(sw)), absDelta(w.plock.absY, y, int(sh))
		}
		w.plock.absSet, w.plock.absX, w.plock.absY = true, x, y
	} else {
		dx, dy = float64(x), float64(y)
	}
	if dx == 0 && dy == 0 {
		return
	}
	w.emit(ptypes.MouseEvent{X: int(w.plock.at.X), Y: int(w.plock.at.Y), DX: dx, DY: dy,
		Buttons: w.lastButtons, Mods: w.mods(), Kind: ptypes.MouseMove})
}

var _ ptypes.PointerLocker = (*Window)(nil)
