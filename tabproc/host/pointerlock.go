package host

// Pointer Lock and fullscreen for a tab's page: the tab asks; the
// browser's UI grabs and hides the pointer or makes the window
// fullscreen, shows whose it is, and ends it on Escape, a tab switch or
// focus loss (ui/pointerlock.go, ui/features.go). The browser checks the
// claim first: for a lock an origin of one of the tab's documents, for
// fullscreen the top-level document's, and a click or key press it sent
// to the committed document just now (one per activation). A new
// document or the tab's exit ends either. When the browser ends one, the
// input before it is used up: the page needs a new click to take it
// again (a compromised tab cannot relock right after Escape).

import (
	"errors"
	"sync"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// pointerLock is one such state (the lock, or fullscreen). mu is held
// while the UI is told, so the UI sees grants and ends in order.
type pointerLock struct {
	mu     sync.Mutex
	on     bool
	origin string
	dead   bool // the tab ended: no more grants
}

// grant handles a request of the page: allowed (checked under mu) says
// whether to grant it; publish tells the UI; refuse tells the tab.
func (t *Tab) grant(s *pointerLock, q proto.PointerLock, publish func(bool, string), allowed func() bool, refuse func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !q.On {
		if s.on {
			s.on = false
			publish(false, s.origin)
		}
		return
	}
	if s.on && s.origin == q.Origin {
		return // another element of the same document
	}
	// Under mu: a commit or exit ending the state waits for this, so
	// its end follows the grant (permCommitted updates the commit time
	// before ending, so a grant seen here is for the new document only
	// with a click in it).
	if s.dead || publish == nil || t.hidden.Load() || !allowed() || !t.activatedSinceCommit() || !t.consumeActivation() {
		refuse()
		return
	}
	s.on, s.origin = true, q.Origin
	publish(true, q.Origin)
}

// end ends the state for the browser (a commit, the tab's exit: dead).
func (s *pointerLock) end(publish func(bool, string), dead bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dead = s.dead || dead
	if s.on {
		s.on = false
		if publish != nil {
			publish(false, s.origin)
		}
	}
}

// endedByBrowser: the UI ended the state (Escape, a tab switch): the
// input before it is used up.
func (t *Tab) endedByBrowser(s *pointerLock) {
	s.mu.Lock()
	s.on = false
	s.mu.Unlock()
	t.act.mu.Lock()
	t.act.consumed = true
	t.act.mu.Unlock()
}

// activatedSinceCommit: the last click or key press went to the
// committed document.
func (t *Tab) activatedSinceCommit() bool {
	t.perm.mu.Lock()
	commit := t.perm.commit
	t.perm.mu.Unlock()
	return t.lastActivation().After(commit)
}

func decodeLockMsg(t *Tab, m wire.Msg) (proto.PointerLock, bool) {
	q, err := proto.DecodePointerLock(m.Payload)
	if err == nil && m.ID != 0 {
		err = errors.New("host: pointer lock or fullscreen as a call")
	}
	if err != nil {
		t.fail(err)
		return q, false
	}
	return q, true
}

// pointerLockMsg handles a KPointerLock.
func (t *Tab) pointerLockMsg(m wire.Msg) {
	q, ok := decodeLockMsg(t, m)
	if !ok {
		return
	}
	t.grant(&t.pl, q, t.o.OnPointerLock, func() bool {
		_, known := t.net.Docs.Find(func(d broker.Doc) bool { return d.Origin != "" && d.Origin == q.Origin })
		return known
	}, func() { t.mux.Notify(proto.KPointerUnlock, nil) })
}

// fullscreenMsg handles a KFullscreen: for the committed top-level
// document only (the engine's rule).
func (t *Tab) fullscreenMsg(m wire.Msg) {
	q, ok := decodeLockMsg(t, m)
	if !ok {
		return
	}
	t.grant(&t.fs, q, t.o.OnFullscreen, func() bool {
		top, ok := t.net.Docs.Top()
		return ok && top.Origin != "" && top.Origin == q.Origin
	}, func() { t.notifyFullscreen(false) })
}

// endPointerLock and endFullscreen end the states on a commit, or for
// good when the tab ended.
func (t *Tab) endPointerLock(exited bool) { t.pl.end(t.o.OnPointerLock, exited) }
func (t *Tab) endFullscreen(exited bool)  { t.fs.end(t.o.OnFullscreen, exited) }

// SetPointerLockState tells the page that the browser ended its lock
// (Escape, a tab switch, focus loss, a failed grab); true is a no-op.
func (t *Tab) SetPointerLockState(on bool) {
	if on {
		return
	}
	t.endedByBrowser(&t.pl)
	t.mux.Notify(proto.KPointerUnlock, nil)
}

// SetFullscreenState tells the page the window's fullscreen state (the
// browser left it on Escape or a tab switch, or confirms it).
func (t *Tab) SetFullscreenState(on bool) {
	if !on {
		t.endedByBrowser(&t.fs)
	}
	t.notifyFullscreen(on)
}

func (t *Tab) notifyFullscreen(on bool) {
	b := byte(0)
	if on {
		b = 1
	}
	t.mux.Notify(proto.KFullscreenState, []byte{b})
}
