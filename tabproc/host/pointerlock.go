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
	"time"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// pointerLock is one such state (the lock, or fullscreen). pub is held
// while the UI is told, so the UI sees grants and ends in order; mu
// guards the fields only (the browser's end, and Wanted, take only mu: a
// callback may call them).
type pointerLock struct {
	pub    sync.Mutex
	mu     sync.Mutex
	on     bool
	origin string
	dead   bool // the tab ended: no more grants
	// Fullscreen: the user's exits rate-limit re-entry (as engine
	// navui.go: 1 s, doubling per exit within a minute, up to 16 s).
	exitStart, lastExit time.Time
	exits               int
}

func (s *pointerLock) set(on bool, origin string) {
	s.mu.Lock()
	s.on, s.origin = on, origin
	s.mu.Unlock()
}

func (s *pointerLock) state() (bool, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on, s.origin, s.dead
}

// wanted reports whether the state is still granted for origin (the UI
// asks before acting on a grant it queued).
func (s *pointerLock) wanted(origin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on && !s.dead && s.origin == origin
}

// reentryBlocked: the user left fullscreen too recently.
func (s *pointerLock) reentryBlocked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastExit.IsZero() {
		return false
	}
	d := fsReentryDelay << min(max(s.exits-1, 0), 4)
	return time.Since(s.lastExit) < d
}

var (
	fsReentryDelay = time.Second
	fsExitWindow   = time.Minute
)

// grant handles a request of the page: allowed (checked under mu) says
// whether to grant it; publish tells the UI; refuse tells the tab.
func (t *Tab) grant(s *pointerLock, q proto.PointerLock, publish func(bool, string), allowed func() bool, refuse func()) {
	s.pub.Lock()
	defer s.pub.Unlock()
	on, origin, dead := s.state()
	if !q.On {
		if on {
			s.set(false, origin)
			publish(false, origin)
		}
		return
	}
	if on && origin == q.Origin {
		return // another element of the same document
	}
	// Under mu: a commit or exit ending the state waits for this, so
	// its end follows the grant (permCommitted updates the commit time
	// before ending, so a grant seen here is for the new document only
	// with a click in it).
	if dead || publish == nil || t.hidden.Load() || !allowed() || !t.activatedSinceCommit() || !t.consumeActivation() {
		refuse()
		return
	}
	s.set(true, q.Origin)
	publish(true, q.Origin)
}

// end ends the state for the browser (a commit, the tab's exit: dead).
func (s *pointerLock) end(publish func(bool, string), dead bool) {
	s.pub.Lock()
	defer s.pub.Unlock()
	s.mu.Lock()
	on, origin := s.on, s.origin
	s.on, s.dead = false, s.dead || dead
	s.mu.Unlock()
	if on && publish != nil {
		publish(false, origin)
	}
}

// endedByBrowser: the UI ended the state (Escape, a tab switch): the
// input before it is used up, and a grant the UI has not acted on yet
// is withdrawn (wanted). Returns whether it was on.
func (t *Tab) endedByBrowser(s *pointerLock) bool {
	s.mu.Lock()
	was := s.on
	s.on = false
	s.mu.Unlock()
	t.act.mu.Lock()
	t.act.consumed = true
	t.act.mu.Unlock()
	return was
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
		return ok && top.Origin != "" && top.Origin == q.Origin && !t.fs.reentryBlocked()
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
	if !on && t.endedByBrowser(&t.fs) {
		// The user left the page's fullscreen: re-entry waits.
		now := time.Now()
		t.fs.mu.Lock()
		if now.Sub(t.fs.exitStart) > fsExitWindow {
			t.fs.exitStart, t.fs.exits = now, 0
		}
		t.fs.exits++
		t.fs.lastExit = now
		t.fs.mu.Unlock()
	}
	t.notifyFullscreen(on)
}

// WithdrawPendingGrants: the user pressed Escape while the UI had no
// lock (lock) or no fullscreen (full) of this page: a grant on its way
// to the UI is ended as by the browser (the input before is used up).
func (t *Tab) WithdrawPendingGrants(lock, full bool) {
	if on, _, _ := t.pl.state(); lock && on {
		t.SetPointerLockState(false)
	}
	if on, _, _ := t.fs.state(); full && on {
		t.SetFullscreenState(false)
	}
}

// PointerLockWanted and FullscreenWanted report whether the page's
// lock or fullscreen for origin still stands: the UI acts on a grant it
// queued only if so (the browser may have ended it meanwhile).
func (t *Tab) PointerLockWanted(origin string) bool { return t.pl.wanted(origin) }
func (t *Tab) FullscreenWanted(origin string) bool  { return t.fs.wanted(origin) }

func (t *Tab) notifyFullscreen(on bool) {
	b := byte(0)
	if on {
		b = 1
	}
	t.mux.Notify(proto.KFullscreenState, []byte{b})
}
