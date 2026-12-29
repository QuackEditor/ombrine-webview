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
