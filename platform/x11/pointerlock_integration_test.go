package x11

import (
	"encoding/binary"
	"testing"
	"time"

	"browser/platform/internal/ptypes"
)

// queryPointer returns the pointer position in win (QueryPointer).
func queryPointer(t *testing.T, win *Window) (int, int) {
	t.Helper()
	rep, err := win.c.roundTrip(newReq(38 /* QueryPointer */, 0, 4).u32(win.id))
	if err != nil || len(rep) < 24 {
		t.Fatalf("QueryPointer: %v (%d bytes)", err, len(rep))
	}
	return int(int16(binary.LittleEndian.Uint16(rep[20:]))), int(int16(binary.LittleEndian.Uint16(rep[22:])))
}

// TestX11PointerLock: while locked, pointer motion comes as relative
// DX/DY at the lock position, with nothing lost when the pointer is
// warped back to the middle of the window; unlocking puts the pointer
// back where it was locked.
func TestX11PointerLock(t *testing.T) {
	win, el := openTest(t, 800, 600)
	waitExpose(t, win)
	warpTo := func(x, y int) {
		win.c.sendVoid(newReq(opWarpPointer, 0, 20).u32(0).u32(win.id).i16(0).i16(0).u16(0).u16(0).i16(int16(x)).i16(int16(y)))
		win.c.sync()
	}
	warpBy := func(dx, dy int) { // relative: generates motion like a mouse
		win.c.sendVoid(newReq(opWarpPointer, 0, 20).u32(0).u32(0).i16(0).i16(0).u16(0).u16(0).i16(int16(dx)).i16(int16(dy)))
		win.c.sync()
	}
	warpTo(50, 60)
	waitEvent(t, win, "move to 50,60", func(e ptypes.Event) bool {
		m, ok := e.(ptypes.MouseEvent)
		return ok && m.Kind == ptypes.MouseMove && m.X == 50 && m.Y == 60
	})
	if err := win.LockPointer(true); err != nil {
		t.Fatal(err)
	}
	win.c.sync()
	// 12 steps of (+30, -10) and back: the pointer leaves the middle
	// quarter several times and is warped back each time
	var sx, sy float64
	moves := 0
	collect := func(want float64, wantY float64) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for sx != want || sy != wantY {
			select {
			case e := <-win.Events():
				m, ok := e.(ptypes.MouseEvent)
				if !ok || m.Kind != ptypes.MouseMove {
					continue
				}
				if m.X != 50 || m.Y != 60 {
					t.Fatalf("locked move at %d,%d, want the lock position 50,60", m.X, m.Y)
				}
				sx, sy = sx+m.DX, sy+m.DY
				moves++
			case <-deadline:
				t.Fatalf("relative motion sums to %v,%v, want %v,%v (%d moves; log %v)", sx, sy, want, wantY, moves, el.get())
			}
		}
	}
	for i := 0; i < 12; i++ {
		warpBy(30, -10)
	}
	collect(360, -120)
	for i := 0; i < 6; i++ {
		warpBy(-45, 25)
	}
	collect(90, 30)
	// bursts without round trips: the motion events of a burst that the
	// server generated before a warp back to the middle arrive after it
	// was sent (a burst of 8 cannot reach the edge from the middle
	// quarter, so the server never clamps motion away)
	for b := 0; b < 5; b++ {
		for i := 0; i < 8; i++ {
			win.c.sendVoid(newReq(opWarpPointer, 0, 20).u32(0).u32(0).i16(0).i16(0).u16(0).u16(0).i16(17).i16(-11))
		}
		win.c.sync()
	}
	collect(90+40*17, 30-40*11)
	if x, y := queryPointer(t, win); x < 0 || y < 0 || x >= 800 || y >= 600 {
		t.Errorf("locked pointer at %d,%d left the window", x, y)
	}
	if err := win.LockPointer(false); err != nil {
		t.Fatal(err)
	}
	win.c.sync()
	if x, y := queryPointer(t, win); x != 50 || y != 60 {
		t.Errorf("pointer at %d,%d after unlocking, want 50,60", x, y)
	}
	// ordinary moves again
	warpBy(5, 5)
	waitEvent(t, win, "unlocked move", func(e ptypes.Event) bool {
		m, ok := e.(ptypes.MouseEvent)
		return ok && m.Kind == ptypes.MouseMove && m.X == 55 && m.Y == 65 && m.DX == 0 && m.DY == 0
	})
}
