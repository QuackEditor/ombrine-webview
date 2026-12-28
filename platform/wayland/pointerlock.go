//go:build linux

package wayland

import (
	"errors"
	"math"

	"browser/platform/internal/ptypes"
)

// Pointer lock (ptypes.PointerLocker) through pointer-constraints-unstable-v1
// (zwp_locked_pointer_v1: the pointer stays where it is and wl_pointer
// motion stops) and relative-pointer-unstable-v1 (zwp_relative_pointer_v1:
// the motion). The cursor is hidden while locked (cursor.go). The lock is
// oneshot: when the compositor ends it (focus moves, a compositor
// shortcut), the objects are destroyed and a PointerUnlockEvent tells the
// browser.

const (
	opConstraintsLockPointer = 1
	opLockedPointerDestroy   = 0
	opRelMgrGetRelative      = 1
	opRelativePointerDestroy = 0
	lifetimeOneshot          = 1
)

var errNoPointerLock = errors.New("wayland: the compositor offers no pointer constraints or relative pointer")

// LockPointer implements ptypes.PointerLocker.
func (w *Window) LockPointer(on bool) error {
	in := w.inp.Load()
	if in == nil {
		if on {
			return errors.New("wayland: no seat")
		}
		return nil
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if !on {
		in.unlockPointerLocked()
		return nil
	}
	if in.plLocked != nil {
		return nil
	}
	if w.constraints == nil || w.relMgr == nil {
		return errNoPointerLock
	}
	if in.pointer == nil {
		return errors.New("wayland: no pointer")
	}
	c, ptr := w.c, in.pointer
	rel, err := c.create(w.relMgr, opRelMgrGetRelative, ifRelativePointer, 1,
		func(*object) handler { return in.handleRelative },
		func(m *msg, o *object) { m.u32(o.id).u32(ptr.id) }, ptr)
	if err != nil {
		return err
	}
	lk, err := c.create(w.constraints, opConstraintsLockPointer, ifLockedPointer, 1,
		func(o *object) handler { return func(op uint16, args []arg) { in.handleLocked(o, op) } },
		func(m *msg, o *object) {
			m.u32(o.id).u32(w.surface.id).u32(ptr.id).u32(0 /* no region: the whole surface */).u32(lifetimeOneshot)
		}, ptr, w.surface)
	if err != nil {
		c.destroy(rel, opRelativePointerDestroy)
		return err
	}
	in.plLocked, in.plRelative = lk, rel
	if in.inside {
		in.applyCursorLocked()
	}
	return nil
}

// unlockPointerLocked destroys the lock objects and shows the cursor
// again; false if nothing was locked. in.mu is held.
func (in *input) unlockPointerLocked() bool {
	if in.plLocked == nil {
		return false
	}
	c := in.w.c
	c.destroy(in.plLocked, opLockedPointerDestroy)
	c.destroy(in.plRelative, opRelativePointerDestroy)
	in.plLocked, in.plRelative = nil, nil
	if in.inside {
		in.applyCursorLocked()
	}
	return true
}

// handleLocked handles zwp_locked_pointer_v1 events of lock o.
func (in *input) handleLocked(o *object, op uint16) {
	if op != 1 { // unlocked
		return
	}
	in.mu.Lock()
	lost := in.plLocked == o && in.unlockPointerLocked()
	in.mu.Unlock()
	if lost {
		in.w.evq.push(ptypes.PointerUnlockEvent{})
	}
}

// handleRelative turns relative_motion into a MouseMove at the pointer's
// position with DX/DY in device pixels.
func (in *input) handleRelative(op uint16, args []arg) {
	if op != 0 || len(args) < 4 {
		return
	}
	dx, dy := args[2].fixed(), args[3].fixed()
	w := in.w
	w.mu.Lock()
	s := w.scale
	w.mu.Unlock()
	in.mu.Lock()
	if in.plLocked == nil {
		in.mu.Unlock()
		return
	}
	e := ptypes.MouseEvent{X: w.toDevice(in.px), Y: w.toDevice(in.py), DX: dx * s, DY: dy * s,
		Buttons: in.buttons, Mods: in.modsLocked(), Kind: ptypes.MouseMove}
	in.mu.Unlock()
	if math.IsNaN(e.DX) || math.IsNaN(e.DY) || e.DX == 0 && e.DY == 0 {
		return
	}
	w.evq.push(e)
}

var _ ptypes.PointerLocker = (*Window)(nil)
