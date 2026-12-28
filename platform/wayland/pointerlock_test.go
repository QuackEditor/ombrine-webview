//go:build linux

package wayland

import (
	"testing"

	"browser/platform/internal/ptypes"
)

// TestFakePointerLock: LockPointer locks the pointer on our surface with
// the cursor hidden; relative motion comes as MouseMove DX/DY at the
// pointer's position; the compositor ending the lock gives a
// PointerUnlockEvent; LockPointer(false) destroys the lock and shows the
// cursor again.
func TestFakePointerLock(t *testing.T) {
	s := newFakeServer(t, append(defaultGlobals(),
		fakeGlobal{9, "zwp_pointer_constraints_v1", 1}, fakeGlobal{10, "zwp_relative_pointer_manager_v1", 1}))
	win := openFake(t, s, 80, 60)
	ptr := s.object("wl_pointer")
	surf := s.surf()
	s.send(newMsg(ptr, 0).u32(s.nextSerial()).u32(surf).fixed(5).fixed(6))
	waitEvent(t, win, "enter", func(e ptypes.Event) bool { m, ok := e.(ptypes.MouseEvent); return ok && m.Kind == ptypes.MouseEnter })
	s.waitReq(t, "wl_pointer.set_cursor", nil)

	lock := func() (locked, rel uint32) {
		t.Helper()
		if err := win.LockPointer(true); err != nil {
			t.Fatal(err)
		}
		r := s.waitReq(t, "zwp_pointer_constraints_v1.lock_pointer", nil)
		if r.args[1].u != surf || r.args[2].u != ptr || !r.args[3].null || r.args[4].u != lifetimeOneshot {
			t.Fatalf("lock_pointer args %+v", r.args)
		}
		s.waitReq(t, "wl_pointer.set_cursor", func(r fakeReq) bool { return r.args[1].null })
		return s.object("zwp_locked_pointer_v1"), s.object("zwp_relative_pointer_v1")
	}
	locked, rel := lock()
	s.send(newMsg(rel, 0).u32(0).u32(0).fixed(3.5).fixed(-2).fixed(3).fixed(-2))
	waitEvent(t, win, "relative move", func(e ptypes.Event) bool {
		m, ok := e.(ptypes.MouseEvent)
		return ok && m.Kind == ptypes.MouseMove && m.DX == 3.5 && m.DY == -2 && m.X == 5 && m.Y == 6
	})

	// the compositor ends the lock
	s.send(newMsg(locked, 1))
	waitEvent(t, win, "PointerUnlockEvent", func(e ptypes.Event) bool { _, ok := e.(ptypes.PointerUnlockEvent); return ok })
	s.waitReq(t, "zwp_locked_pointer_v1.destroy", nil)
	s.waitReq(t, "wl_pointer.set_cursor", func(r fakeReq) bool { return !r.args[1].null })

	// the browser ends it
	lock()
	if err := win.LockPointer(false); err != nil {
		t.Fatal(err)
	}
	s.waitReq(t, "zwp_locked_pointer_v1.destroy", nil)
	s.waitReq(t, "zwp_relative_pointer_v1.destroy", nil)
	s.waitReq(t, "wl_pointer.set_cursor", func(r fakeReq) bool { return !r.args[1].null })
}

// TestFakePointerLockUnsupported: without the protocols LockPointer fails.
func TestFakePointerLockUnsupported(t *testing.T) {
	s := newFakeServer(t, nil)
	win := openFake(t, s, 80, 60)
	_ = s.object("wl_pointer")
	if err := win.LockPointer(true); err == nil {
		t.Fatal("LockPointer succeeded without pointer constraints")
	}
	if err := win.LockPointer(false); err != nil {
		t.Fatal(err)
	}
}

// TestRealPointerLockRequests: a real compositor accepts the lock and
// unlock requests (a malformed request would be a fatal protocol error)
// or LockPointer reports that it lacks the protocols.
func TestRealPointerLockRequests(t *testing.T) {
	win := openReal(t, 120, 90)
	if win.constraints == nil || win.relMgr == nil {
		t.Skip("the test compositor offers no pointer constraints or relative pointer")
	}
	win.c.roundtrip() // the seat's capabilities
	if in := win.inp.Load(); in == nil || func() bool { in.mu.Lock(); defer in.mu.Unlock(); return in.pointer == nil }() {
		t.Skip("the test compositor has no pointer")
	}
	for i := 0; i < 3; i++ {
		if err := win.LockPointer(true); err != nil {
			t.Fatal(err)
		}
		if err := win.LockPointer(false); err != nil {
			t.Fatal(err)
		}
	}
	if err := win.c.roundtrip(); err != nil {
		t.Fatalf("compositor rejected the requests: %v", err)
	}
}

// TestQueueCoalesceSumsRelativeMotion: coalesced moves keep the sum of
// their relative motion.
func TestQueueCoalesceSumsRelativeMotion(t *testing.T) {
	var q evQueue
	q.init()
	q.push(ptypes.MouseEvent{Kind: ptypes.MouseMove, DX: 3, DY: -1})
	q.push(ptypes.MouseEvent{Kind: ptypes.MouseMove, DX: 4, DY: 2})
	if len(q.q) != 1 {
		t.Fatalf("%d items", len(q.q))
	}
	if m := q.q[0].(ptypes.MouseEvent); m.DX != 7 || m.DY != 1 {
		t.Fatalf("coalesced move %+v, want DX 7 DY 1", m)
	}
}
