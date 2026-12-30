package proto

import (
	"math"

	"browser/platform"
	"browser/tabproc/wire"
)

// Touch input (ui.Page's touch methods for a page in a tab process).
// Everything goes in KInput, in order with mouse, wheel and keys; a
// touch event carries a number, and the tab answers it with KTouchAck.

// TouchAck is the page's answer to a touch event (engine.TouchAck).
type TouchAck struct {
	Seq         uint64
	Prevented   bool
	Allow       uint8 // engine.TouchAllow bits
	Dropped     bool
	PullRefresh bool
}

// TouchInput is one decoded touch input message.
type TouchInput struct {
	Op      uint8 // TouchEvent, TouchTap, TouchScroll, TouchHold
	Seq     uint64
	Ev      platform.TouchEvent
	Panning bool
	X, Y    int // TouchTap, TouchScroll: page-area device pixels
	DX, DY  float64
	Mods    platform.Mods
	Hold    bool    // TouchHold: true holds, false releases
	Scale   float64 // Pinch: the scale change since the last step
	FX, FY  float64 // Pinch, DoubleTap: page-area device pixels
	// ContextCmd: the menu's ID, the command and its argument; TSelCmd:
	// the command. TSelMove: Handle (0 start, 1 end), X, Y, Begin.
	// TSelClear: Begin is collapse.
	ID       uint64
	Cmd, Arg string
	Handle   int
	Begin    bool
}

// TouchInput ops.
const (
	TouchEvent  = inTouch
	TouchTap    = inTap
	TouchScroll = inTouchScroll
	TouchHold   = inTouchHold
	Pinch       = inPinch
	PinchEnd    = inPinchEnd
	DoubleTap   = inDoubleTap
	ContextCmd  = inContextCmd
	TSelMove    = inTSelMove
	TSelCmd     = inTSelCmd
	TSelClear   = inTSelClear
	LongPress   = inLongPress
)

// maxTouchCoord bounds touch coordinates (as DecodeInput's).
const maxTouchCoord = 32768

// EncodeTouch encodes a raw touch event, numbered seq; nil if it has
// more fingers than a touch event may.
func EncodeTouch(seq uint64, ev platform.TouchEvent, panning bool) []byte {
	if len(ev.Points) > platform.MaxTouchPoints {
		return nil
	}
	var w wire.Writer
	w.U8(inTouch)
	w.U64(seq)
	w.U8(uint8(ev.Phase))
	w.I64(int64(ev.Changed))
	w.U32(uint32(ev.Mods))
	w.I64(ev.Time)
	w.Bool(panning)
	w.U8(uint8(len(ev.Points)))
	for _, p := range ev.Points {
		// pressure and radius clamped as the engine does (sanitizeTouch);
		// anything else out of range does not decode (SendTouch drops it)
		pr, rad := p.Pressure, p.Radius
		if !(pr >= 0) {
			pr = 0
		}
		pr = min(pr, 1)
		if !(rad >= 0) {
			rad = 0
		}
		rad = min(rad, maxTouchCoord)
		w.I64(int64(p.ID))
		w.F64(p.X)
		w.F64(p.Y)
		w.F64(pr)
		w.F64(rad)
		w.U8(uint8(p.Tool))
	}
	return w.Out()
}

// EncodeTap encodes a tap at x, y.
func EncodeTap(x, y int, mods platform.Mods) []byte {
	var w wire.Writer
	w.U8(inTap)
	w.I64(int64(x))
	w.I64(int64(y))
	w.U32(uint32(mods))
	return w.Out()
}

// EncodeTouchScroll encodes a scroll by dx, dy of the scroller at x, y.
func EncodeTouchScroll(x, y int, dx, dy float64) []byte {
	var w wire.Writer
	w.U8(inTouchScroll)
	w.I64(int64(x))
	w.I64(int64(y))
	w.F64(dx)
	w.F64(dy)
	return w.Out()
}

// EncodeTouchHold encodes a HoldTouchScroll hold (true) or release.
func EncodeTouchHold(hold bool) []byte {
	var w wire.Writer
	w.U8(inTouchHold)
	w.Bool(hold)
	return w.Out()
}

// EncodePinch encodes a pinch step (engine.Page.PinchZoom).
func EncodePinch(scaleDelta, fx, fy float64) []byte {
	var w wire.Writer
	w.U8(inPinch)
	if !(scaleDelta > 0) {
		scaleDelta = 1 // NaN or not a scale: no change
	}
	w.F64(min(max(scaleDelta, 1e-3), 1e3)) // what the tab accepts (the engine clamps alike)
	w.F64(fx)
	w.F64(fy)
	return w.Out()
}

// EncodePinchEnd encodes the end of a pinch.
func EncodePinchEnd() []byte { return []byte{inPinchEnd} }

// EncodeDoubleTap encodes a double tap at x, y (engine.Page.DoubleTapZoom).
func EncodeDoubleTap(x, y float64) []byte {
	var w wire.Writer
	w.U8(inDoubleTap)
	w.F64(x)
	w.F64(y)
	return w.Out()
}

// IsTouchInput reports whether a KInput payload is touch input
// (DecodeTouchInput) rather than an event for DecodeInput.
func IsTouchInput(b []byte) bool {
	return len(b) > 0 && b[0] >= inTouch && b[0] <= inLongPress
}

func finiteIn(v, lim float64) bool { return !math.IsNaN(v) && v >= -lim && v <= lim }

// DecodeTouchInput decodes touch input; coordinates, deltas and finger
// fields are bounded.
func DecodeTouchInput(b []byte) (TouchInput, error) {
	r := wire.NewReader(b)
	in := TouchInput{Op: r.U8()}
	coord := func() (int, bool) {
		v := r.I64()
		return int(v), v >= -maxTouchCoord/2 && v <= maxTouchCoord
	}
	ok := true
	switch in.Op {
	case inTouch:
		in.Seq = r.U64()
		in.Ev.Phase = platform.TouchPhase(r.U8())
		changed := r.I64()
		in.Ev.Mods = platform.Mods(r.U32())
		in.Ev.Time = r.I64()
		in.Panning = r.Bool()
		n := int(r.U8())
		if n > platform.MaxTouchPoints || in.Ev.Phase > platform.TouchCancel || changed < -1 || changed >= int64(n) {
			return TouchInput{}, ErrBad
		}
		in.Ev.Changed = int(changed)
		in.Ev.Points = make([]platform.TouchPoint, n)
		for i := range in.Ev.Points {
			p := &in.Ev.Points[i]
			id := r.I64()
			p.X, p.Y, p.Pressure, p.Radius = r.F64(), r.F64(), r.F64(), r.F64()
			p.Tool = platform.TouchTool(r.U8())
			p.ID = int(id)
			ok = ok && id >= 0 && id < 1024 && finiteIn(p.X, maxTouchCoord) && finiteIn(p.Y, maxTouchCoord) &&
				finiteIn(p.Pressure, 1) && finiteIn(p.Radius, maxTouchCoord) && p.Tool <= platform.ToolEraser
		}
	case inTap:
		var okx, oky bool
		in.X, okx = coord()
		in.Y, oky = coord()
		in.Mods = platform.Mods(r.U32())
		ok = okx && oky
	case inTouchScroll:
		var okx, oky bool
		in.X, okx = coord()
		in.Y, oky = coord()
		in.DX, in.DY = r.F64(), r.F64()
		ok = okx && oky && finiteIn(in.DX, 1e6) && finiteIn(in.DY, 1e6)
	case inTouchHold:
		in.Hold = r.Bool()
	case inPinch:
		in.Scale, in.FX, in.FY = r.F64(), r.F64(), r.F64()
		ok = in.Scale >= 1e-3 && in.Scale <= 1e3 && finiteIn(in.FX, maxTouchCoord) && finiteIn(in.FY, maxTouchCoord)
	case inPinchEnd:
	case inDoubleTap:
		in.FX, in.FY = r.F64(), r.F64()
		ok = finiteIn(in.FX, maxTouchCoord) && finiteIn(in.FY, maxTouchCoord)
	case inContextCmd:
		in.ID, in.Cmd, in.Arg = r.U64(), r.Str(MaxMenuCmd), r.Str(MaxMenuArg)
		ok = in.ID != 0 && in.Cmd != ""
	case inTSelMove:
		in.Handle = int(r.U8())
		var okx, oky bool
		in.X, okx = coord()
		in.Y, oky = coord()
		in.Begin = r.Bool()
		ok = okx && oky && in.Handle <= 1
	case inTSelCmd:
		in.Cmd = r.Str(MaxMenuCmd)
		ok = in.Cmd != ""
	case inTSelClear:
		in.Begin = r.Bool()
	case inLongPress:
		in.Seq = r.U64()
		var okx, oky bool
		in.X, okx = coord()
		in.Y, oky = coord()
		in.Mods = platform.Mods(r.U32())
		ok = okx && oky
	default:
		return TouchInput{}, ErrBad
	}
	if !ok || r.Done() != nil {
		return TouchInput{}, ErrBad
	}
	return in, nil
}

// Encode encodes the answer.
func (a TouchAck) Encode() []byte {
	var w wire.Writer
	w.U64(a.Seq)
	w.Bool(a.Prevented)
	w.U8(a.Allow)
	w.Bool(a.Dropped)
	w.Bool(a.PullRefresh)
	return w.Out()
}

// DecodeTouchAck decodes an answer; Allow keeps only the four
// engine.TouchAllow bits.
func DecodeTouchAck(b []byte) (TouchAck, error) {
	r := wire.NewReader(b)
	a := TouchAck{Seq: r.U64(), Prevented: r.Bool(), Allow: r.U8() & 0xF, Dropped: r.Bool(), PullRefresh: r.Bool()}
	if r.Done() != nil {
		return TouchAck{}, ErrBad
	}
	return a, nil
}
