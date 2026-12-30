package host

// The browser's autoplay gate: sound a tab process sends plays only
// once the user has clicked, typed or touched in the tab since its
// top-level origin last changed (Chromium's sticky activation, carried
// over same-origin navigations), or pressed play in the OS media
// controls, unless the Autoplay setting allows sound for the site or
// the page may use the camera or the microphone (calls, as the engine
// exempts them). The tab's engine applies the setting itself, finer
// (KPermState's Autoplay); this bound is the browser's own, from its
// own records, so a compromised tab cannot play sound without the
// user's input. Sound held back is silence and does not show the
// speaker icon.

import (
	"sync"
	"time"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

type autoplayGate struct {
	mu      sync.Mutex
	doc     broker.DocID // the top-level document the gate is for
	origin  string       // its origin ("": opaque)
	since   time.Time    // when the origin became the top-level one (zero: no document yet)
	mode    uint8        // the document's Autoplay setting (proto.Autoplay*)
	calls   bool         // its origin may use the camera or the microphone (stored)
	mediaAt time.Time    // the last OS media controls action that plays
}

// autoplayOf is the Autoplay setting for a top-level document: the one
// recorded at its commit (a change of the setting applies from the next
// document, as in one process), else the browser's current one.
func (t *Tab) autoplayOf(top broker.Doc) uint8 {
	if t.o.AutoplayMode == nil || top.URL == nil {
		return proto.AutoplayUnset
	}
	g := &t.autoplay
	g.mu.Lock()
	if !g.since.IsZero() && g.doc == top.ID {
		m := g.mode
		g.mu.Unlock()
		return m
	}
	g.mu.Unlock()
	return t.o.AutoplayMode(top.URL.String())
}

// callsAllowed: the origin may use the camera or the microphone, as
// stored.
func (t *Tab) callsAllowed(origin string) bool {
	if t.o.CaptureDecision == nil || origin == "" || origin == "null" {
		return false
	}
	cam, mic := t.o.CaptureDecision(origin)
	return cam == proto.DecisionAllow || mic == proto.DecisionAllow
}

// autoplayCommitted follows a new top-level document (under stateMu,
// before its permission state is sent): another origin, or an opaque
// one, closes the gate until the user's next input.
func (t *Tab) autoplayCommitted() {
	if t.o.AutoplayMode == nil {
		return
	}
	top, ok := t.net.Docs.Top()
	if !ok {
		return
	}
	var mode uint8 = proto.AutoplayUnset
	if top.URL != nil {
		mode = t.o.AutoplayMode(top.URL.String())
	}
	calls := t.callsAllowed(top.Origin)
	g := &t.autoplay
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.since.IsZero() || top.Origin == "" || top.Origin == "null" || top.Origin != g.origin {
		g.origin, g.since = top.Origin, time.Now()
	}
	g.doc, g.mode, g.calls = top.ID, mode, calls
}

// autoplayRefresh follows a change of the stored permissions (under
// stateMu): the camera and microphone exemption, for the same document.
func (t *Tab) autoplayRefresh() {
	if t.o.AutoplayMode == nil {
		return
	}
	top, ok := t.net.Docs.Top()
	if !ok {
		return
	}
	calls := t.callsAllowed(top.Origin)
	g := &t.autoplay
	g.mu.Lock()
	if g.doc == top.ID {
		g.calls = calls
	}
	g.mu.Unlock()
}

// autoplayMediaAction records an OS media controls action that starts
// playback: the user's own request to hear the tab.
func (t *Tab) autoplayMediaAction(action string) {
	switch action {
	case "play", "nexttrack", "previoustrack", "skipad":
		t.autoplay.mu.Lock()
		t.autoplay.mediaAt = time.Now()
		t.autoplay.mu.Unlock()
	}
}

// soundAllowed reports whether the tab's sound may play now.
func (t *Tab) soundAllowed() bool {
	if t.o.AutoplayMode == nil {
		return true // no setting given (tests)
	}
	act := t.lastActivation()
	g := &t.autoplay
	g.mu.Lock()
	doc := g.doc
	open := g.mode == proto.AutoplayAllow || g.calls || !g.since.IsZero() && (act.After(g.since) || g.mediaAt.After(g.since))
	g.mu.Unlock()
	if open {
		return true
	}
	// capturing now, or allowed this time for the document (as the
	// engine's CapturePermitted)
	t.capt.mu.Lock()
	defer t.capt.mu.Unlock()
	return t.capt.live.Camera || t.capt.live.Microphone ||
		t.capt.grant.doc == doc && doc != 0 && (t.capt.grant.camera || t.capt.grant.microphone)
}
