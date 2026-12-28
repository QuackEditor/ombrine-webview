//go:build darwin && !ios

package darwin

import (
	"testing"

	"github.com/ebitengine/purego"

	"browser/platform/internal/ptypes"
)

// TestGUIPointerLock: while locked, mouse moves come as DX/DY (device
// pixels, y down) at the lock position and the cursor is hidden;
// unlocking shows it again. The move is a CGEvent with its delta fields
// set, delivered to the view (no Accessibility permission needed).
func TestGUIPointerLock(t *testing.T) {
	win := openTest(t, 200, 100)
	drain(win)
	cg, err := purego.Dlopen(fwCoreGraphic, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var createMouse func(src uintptr, typ uint32, p nsPoint, button uint32) uintptr
	var setField func(ev uintptr, field uint32, v int64)
	var cfRelease func(uintptr)
	purego.RegisterLibFunc(&createMouse, cg, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&setField, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
	const cgMouseMoved, deltaXField, deltaYField = 5, 4, 5

	// the position to lock at (an NSEventTypeMouseMoved event, given to
	// the view: -[NSWindow sendEvent:] does not route moves there)
	if err := mainSync(func() {
		cr := msgRect(msg(win.nswin, "contentView"), "frame")
		ev := msg(class("NSEvent"),
			"mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:",
			uint64(5), nsPoint{50, cr.H - 30}, uint64(0), float64(0), int64(msg(win.nswin, "windowNumber")), uintptr(0), int64(0), int64(0), float32(0))
		msg(win.view, "mouseMoved:", ev)
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, win, "move", func(e ptypes.Event) bool { m, ok := e.(ptypes.MouseEvent); return ok && m.Kind == ptypes.MouseMove })
	// never from the background: not the key window, no lock
	key := false
	mainSync(func() { key = msgBool(win.nswin, "isKeyWindow") })
	if !key {
		if err := win.LockPointer(true); err == nil {
			t.Fatal("locked without being the key window")
		}
		// a test binary started over ssh cannot become the active app:
		// the rest runs as if the window had the focus
		old := isKeyWindow
		isKeyWindow = func(*Window) bool { return true }
		t.Cleanup(func() { isKeyWindow = old })
	}
	if err := win.LockPointer(true); err != nil {
		t.Fatal(err)
	}
	var hidden bool
	mainSync(func() { hidden = win.cursorHidden })
	if !hidden {
		t.Error("cursor shown while locked")
	}
	if err := mainSync(func() {
		ev := createMouse(0, cgMouseMoved, nsPoint{300, 300}, 0)
		if ev == 0 {
			t.Error("CGEventCreateMouseEvent failed")
			return
		}
		defer cfRelease(ev)
		setField(ev, deltaXField, 7)
		setField(ev, deltaYField, -3)
		ns := msg(class("NSEvent"), "eventWithCGEvent:", ev)
		msg(win.view, "mouseMoved:", ns)
	}); err != nil {
		t.Fatal(err)
	}
	s := win.ScaleFactor()
	e := waitFor(t, win, "locked move", func(e ptypes.Event) bool {
		m, ok := e.(ptypes.MouseEvent)
		return ok && m.Kind == ptypes.MouseMove && (m.DX != 0 || m.DY != 0)
	}).(ptypes.MouseEvent)
	wx, wy := int(50*s), int(30*s)
	if e.DX != 7*s || e.DY != -3*s || e.X < wx-1 || e.X > wx+1 || e.Y < wy-1 || e.Y > wy+1 {
		t.Errorf("locked move %+v, want DX %v DY %v at ~(%d,%d)", e, 7*s, -3*s, wx, wy)
	}
	if err := win.LockPointer(false); err != nil {
		t.Fatal(err)
	}
	var on bool
	mainSync(func() { on, hidden = win.plock.on, win.cursorHidden })
	if on || hidden && !win.mouseInside {
		t.Errorf("after unlocking: locked %v, cursor hidden %v", on, hidden)
	}
}
