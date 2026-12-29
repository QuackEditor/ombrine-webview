package tab

import (
	"browser/engine"
	"browser/tabproc/proto"
)

// maxHolds bounds the touch scroll holds the browser keeps open (a pan
// and a fling overlap at handoff; more means a stuck browser).
const maxHolds = 16

// touch runs a touch input message from the browser on page p (the mux
// goroutine: in order with the other input).
func (t *tab) touch(p *engine.Page, in proto.TouchInput) {
	switch in.Op {
	case proto.TouchEvent:
		ch := p.SendTouch(in.Ev, in.Panning)
		seq := in.Seq
		go func() {
			a := <-ch // exactly one answer (engine.SendTouch)
			t.mux.Notify(proto.KTouchAck, proto.TouchAck{Seq: seq, Prevented: a.Prevented, Allow: uint8(a.Allow),
				Dropped: a.Dropped, PullRefresh: a.PullRefresh}.Encode())
		}()
	case proto.TouchTap:
		p.Tap(in.X, in.Y, in.Mods)
	case proto.TouchScroll:
		p.TouchScroll(in.X, in.Y, in.DX, in.DY)
	case proto.Pinch:
		p.PinchZoom(in.Scale, in.FX, in.FY)
	case proto.PinchEnd:
		p.PinchEnd()
	case proto.DoubleTap:
		p.DoubleTapZoom(in.FX, in.FY)
	case proto.ContextCmd:
		p.ContextCommand(in.ID, in.Cmd, in.Arg)
	case proto.TSelMove:
		p.TouchSelectionMove(in.Handle, in.X, in.Y, in.Begin)
	case proto.TSelCmd:
		p.TouchSelectionCommand(in.Cmd)
	case proto.TSelClear:
		p.TouchSelectionClear(in.Begin)
	case proto.LongPress:
		ch := p.TouchLongPress(in.X, in.Y, in.Mods)
		seq := in.Seq
		go func() { // exactly one answer (engine.TouchLongPress)
			t.mux.Notify(proto.KLongPressAck, proto.LongPressAck{Seq: seq, Result: uint8(<-ch)}.Encode())
		}()
	case proto.TouchHold:
		t.mu.Lock()
		var release func()
		if in.Hold {
			if len(t.holds) >= maxHolds { // release the oldest: scrollend may come early, never never
				release, t.holds = t.holds[0], t.holds[1:]
			}
			t.holds = append(t.holds, p.HoldTouchScroll())
		} else if len(t.holds) > 0 {
			release, t.holds = t.holds[0], t.holds[1:]
		}
		t.mu.Unlock()
		if release != nil {
			release()
		}
	}
}

// reportScale tells the browser the page scale and its limits when they
// changed (after a frame: a pinch, a double tap, a viewport meta tag or
// a resize changes the rendering).
func (t *tab) reportScale(p *engine.Page) {
	s, lo, hi := p.PageScale()
	clamp := func(v float64) float64 { // what the browser accepts
		if !(v >= 0) {
			return 0 // NaN
		}
		return min(v, proto.MaxPageScale)
	}
	s, lo, hi = clamp(s), clamp(lo), clamp(hi)
	t.mu.Lock()
	same := t.state.Scale == s && t.state.MinScale == lo && t.state.MaxScale == hi
	t.mu.Unlock()
	if same || !(lo <= hi) {
		return
	}
	t.setState(func(st *proto.State) { st.Scale, st.MinScale, st.MaxScale = s, lo, hi })
}
