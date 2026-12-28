//go:build windows

package windows

import (
	"testing"
	"time"
	"unsafe"

	"browser/platform/internal/ptypes"
)

// TestPointerLockRawInput: while locked, relative mouse input comes as
// MouseMove DX/DY at the lock position from raw input, the pointer stays
// in the client area, and unlocking puts it back where it was locked.
func TestPointerLockRawInput(t *testing.T) {
	win := openTest(t, 300, 200)
	waitExpose(t, win)
	foreground(t, win)
	pt := point{60, 50}
	procClientToScreen.Call(win.hwnd, uintptr(unsafe.Pointer(&pt)))
	procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
	waitEvent(t, win, "move to 60,50", func(e ptypes.Event) bool {
		m, ok := e.(ptypes.MouseEvent)
		return ok && (m.Kind == ptypes.MouseMove || m.Kind == ptypes.MouseEnter) && m.X == 60 && m.Y == 50
	})
	if err := win.LockPointer(true); err != nil {
		t.Fatal(err)
	}
	var in []msInput
	for i := 0; i < 20; i++ {
		in = append(in, msInput{Type: inputMouse, Mi: mouseInput{Dx: 25, Dy: -9, Flags: mouseeventfMove}})
	}
	sendMouse(in)
	var sx, sy float64
	deadline := time.After(5 * time.Second)
	for sx != 500 || sy != -180 {
		select {
		case e := <-win.Events():
			m, ok := e.(ptypes.MouseEvent)
			if !ok || m.Kind != ptypes.MouseMove {
				continue
			}
			if m.X != 60 || m.Y != 50 {
				t.Fatalf("locked move at %d,%d", m.X, m.Y)
			}
			sx, sy = sx+m.DX, sy+m.DY
		case <-deadline:
			t.Fatalf("relative motion sums to %v,%v, want 500,-180", sx, sy)
		}
	}
	var cur point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
	tl, br := point{0, 0}, point{300, 200}
	procClientToScreen.Call(win.hwnd, uintptr(unsafe.Pointer(&tl)))
	procClientToScreen.Call(win.hwnd, uintptr(unsafe.Pointer(&br)))
	if cur.X < tl.X || cur.Y < tl.Y || cur.X >= br.X || cur.Y >= br.Y {
		t.Errorf("locked pointer at %+v left the client area %+v-%+v", cur, tl, br)
	}
	if err := win.LockPointer(false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
	if cur != pt {
		t.Errorf("pointer at %+v after unlocking, want %+v", cur, pt)
	}
}
