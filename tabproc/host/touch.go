package host

import (
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
)

// Touch input for the tab's page (ui.Page's touch methods). Raw touch
// events are numbered; the tab answers each with KTouchAck. The answers
// only steer this tab's own panning and zooming in the browser, so a
// wrong or missing one (the browser times out) harms no one else.

// maxTouchPending bounds the answers awaited: a tab that stops answering
// loses its oldest ones (their channels get Dropped, as for a closed
// page) rather than growing the table.
const maxTouchPending = 64

type touchState struct {
	mu      sync.Mutex
	seq     uint64
	pending map[uint64]chan proto.TouchAck
	order   []uint64 // pending, oldest first
	ended   bool     // the tab's connection ended: no answer will come
}

// dropTouches answers every pending touch with Dropped, and every later
// one at once: the connection to the tab ended.
func (t *Tab) dropTouches() {
	ts := &t.touch
	ts.mu.Lock()
	ts.ended = true
	pending := ts.pending
	ts.pending, ts.order = nil, nil
	ts.mu.Unlock()
	for seq, ch := range pending {
		ch <- proto.TouchAck{Seq: seq, Dropped: true}
	}
}

// SendTouch sends a raw touch event (page-area device pixels). The
// channel (buffered) receives exactly one answer: the page's, or Dropped
// if the event was not sent, the tab stopped answering (64 later events
// went unanswered) or its connection ended.
func (t *Tab) SendTouch(ev platform.TouchEvent, panning bool) <-chan proto.TouchAck {
	ch := make(chan proto.TouchAck, 1)
	ts := &t.touch
	ts.mu.Lock()
	ts.seq++
	seq := ts.seq
	b := proto.EncodeTouch(seq, ev, panning)
	if _, err := proto.DecodeTouchInput(b); b == nil || err != nil || ts.ended {
		// more fingers, or values the tab would refuse (then it would
		// not answer); or no tab to answer
		ts.mu.Unlock()
		ch <- proto.TouchAck{Seq: seq, Dropped: true}
		return ch
	}
	if ts.pending == nil {
		ts.pending = map[uint64]chan proto.TouchAck{}
	}
	if len(ts.order) >= maxTouchPending {
		old := ts.order[0]
		ts.order = ts.order[1:]
		if c, ok := ts.pending[old]; ok {
			delete(ts.pending, old)
			c <- proto.TouchAck{Seq: old, Dropped: true}
		}
	}
	ts.pending[seq] = ch
	ts.order = append(ts.order, seq)
	ts.mu.Unlock()
	if ev.Phase == platform.TouchEnd {
		t.activated() // pageui.go: touchend is a user activation (HTML)
	}
	if t.mux.Notify(proto.KInput, b) != nil {
		t.touchAck(proto.TouchAck{Seq: seq, Dropped: true})
	}
	return ch
}

// touchAck delivers an answer; unknown or repeated numbers are ignored.
func (t *Tab) touchAck(a proto.TouchAck) {
	ts := &t.touch
	ts.mu.Lock()
	ch, ok := ts.pending[a.Seq]
	if ok {
		delete(ts.pending, a.Seq)
		for i, s := range ts.order {
			if s == a.Seq {
				ts.order = append(ts.order[:i], ts.order[i+1:]...)
				break
			}
		}
	}
	ts.mu.Unlock()
	if ok {
		ch <- a
	}
}

// Tap sends a tap the browser recognised (page-area device pixels): a
// user activation.
func (t *Tab) Tap(x, y int, mods platform.Mods) {
	t.activated()
	t.mux.Notify(proto.KInput, proto.EncodeTap(x, y, mods))
}

// TouchScroll scrolls the scroller under x, y by dx, dy (as
// engine.Page.TouchScroll; goroutine-safe).
func (t *Tab) TouchScroll(x, y int, dx, dy float64) {
	t.mux.Notify(proto.KInput, proto.EncodeTouchScroll(x, y, dx, dy))
}

// HoldTouchScroll delays the page's scrollend through a drag or fling,
// as engine.Page.HoldTouchScroll; call the release once.
func (t *Tab) HoldTouchScroll() func() {
	t.mux.Notify(proto.KInput, proto.EncodeTouchHold(true))
	var once sync.Once
	return func() {
		once.Do(func() { t.mux.Notify(proto.KInput, proto.EncodeTouchHold(false)) })
	}
}

// activated records a user activation (as a mouse press does).
func (t *Tab) activated() {
	t.unloadActive.Store(true)
	t.act.mu.Lock()
	t.act.last, t.act.consumed = time.Now(), false
	t.act.mu.Unlock()
}

// PinchZoom sends a pinch step (as engine.Page.PinchZoom).
func (t *Tab) PinchZoom(scaleDelta, fx, fy float64) {
	t.mux.Notify(proto.KInput, proto.EncodePinch(scaleDelta, fx, fy))
}

// PinchEnd ends a pinch.
func (t *Tab) PinchEnd() { t.mux.Notify(proto.KInput, proto.EncodePinchEnd()) }

// DoubleTapZoom zooms in or out around x, y (as engine.Page.DoubleTapZoom).
func (t *Tab) DoubleTapZoom(x, y float64) {
	t.mux.Notify(proto.KInput, proto.EncodeDoubleTap(x, y))
}
