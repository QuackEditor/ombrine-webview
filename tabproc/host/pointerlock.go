package host

// Pointer Lock for a tab's page: the tab asks; the browser's UI grabs
// and hides the pointer, shows whose lock it is, and ends it on Escape,
// a tab switch or focus loss (ui/pointerlock.go). The browser checks the
// claim first: a document of this tab, and a click or key press it sent
// to this document just now (one lock per activation). A new document ends the lock.

import (
	"errors"
	"sync"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

type pointerLock struct {
	mu     sync.Mutex
	on     bool
	origin string
}

// pointerLockMsg handles a KPointerLock.
func (t *Tab) pointerLockMsg(m wire.Msg) {
	q, err := proto.DecodePointerLock(m.Payload)
	if err == nil && m.ID != 0 {
		err = errors.New("host: pointer lock as a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	if !q.On {
		t.endPointerLock(false)
		return
	}
	_, known := t.net.Docs.Find(func(d broker.Doc) bool { return d.Origin != "" && d.Origin == q.Origin })
	t.pl.mu.Lock()
	again := t.pl.on && t.pl.origin == q.Origin // moved to another element
	t.pl.mu.Unlock()
	if again {
		return
	}
	t.perm.mu.Lock()
	commit := t.perm.commit
	t.perm.mu.Unlock()
	// The click is in this document (after its commit), and used up.
	if !known || t.o.OnPointerLock == nil || t.hidden.Load() || !t.lastActivation().After(commit) || !t.consumeActivation() {
		t.mux.Notify(proto.KPointerUnlock, nil)
		return
	}
	t.pl.mu.Lock()
	t.pl.on, t.pl.origin = true, q.Origin
	t.pl.mu.Unlock()
	t.o.OnPointerLock(true, q.Origin)
}

// endPointerLock: the page unlocked (or its document went away: tell
// the tab too).
func (t *Tab) endPointerLock(tellTab bool) {
	t.pl.mu.Lock()
	on, o := t.pl.on, t.pl.origin
	t.pl.on = false
	t.pl.mu.Unlock()
	if !on {
		return
	}
	if t.o.OnPointerLock != nil {
		t.o.OnPointerLock(false, o)
	}
	if tellTab {
		t.mux.Notify(proto.KPointerUnlock, nil)
	}
}

// SetPointerLockState tells the page that the browser ended its lock
// (Escape, a tab switch, focus loss, a failed grab); true is a no-op.
func (t *Tab) SetPointerLockState(on bool) {
	if on {
		return
	}
	t.pl.mu.Lock()
	t.pl.on = false
	t.pl.mu.Unlock()
	t.mux.Notify(proto.KPointerUnlock, nil)
}

// fullscreenMsg handles a KFullscreen: as a lock, for the committed
// top-level document only (the engine's rule).
func (t *Tab) fullscreenMsg(m wire.Msg) {
	q, err := proto.DecodePointerLock(m.Payload)
	if err == nil && m.ID != 0 {
		err = errors.New("host: fullscreen as a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	if !q.On {
		t.endFullscreen()
		return
	}
	top, ok := t.net.Docs.Top()
	t.fs.mu.Lock()
	again := t.fs.on && t.fs.origin == q.Origin // another element
	t.fs.mu.Unlock()
	if again {
		if t.o.OnFullscreen != nil {
			t.o.OnFullscreen(true, q.Origin) // the UI confirms it again
		}
		return
	}
	t.perm.mu.Lock()
	commit := t.perm.commit
	t.perm.mu.Unlock()
	if !ok || top.Origin == "" || q.Origin != top.Origin || t.o.OnFullscreen == nil || t.hidden.Load() ||
		!t.lastActivation().After(commit) || !t.consumeActivation() {
		t.SetFullscreenState(false)
		return
	}
	t.fs.mu.Lock()
	t.fs.on, t.fs.origin = true, q.Origin
	t.fs.mu.Unlock()
	t.o.OnFullscreen(true, q.Origin)
}

// endFullscreen: the page left fullscreen, its document went away or
// the tab ended.
func (t *Tab) endFullscreen() {
	t.fs.mu.Lock()
	on, o := t.fs.on, t.fs.origin
	t.fs.on = false
	t.fs.mu.Unlock()
	if on && t.o.OnFullscreen != nil {
		t.o.OnFullscreen(false, o)
	}
}

// SetFullscreenState tells the page the window's fullscreen state (the
// browser left it on Escape or a tab switch, or confirms it).
func (t *Tab) SetFullscreenState(on bool) {
	if !on {
		t.fs.mu.Lock()
		t.fs.on = false
		t.fs.mu.Unlock()
	}
	b := byte(0)
	if on {
		b = 1
	}
	t.mux.Notify(proto.KFullscreenState, []byte{b})
}
