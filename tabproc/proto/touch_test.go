package proto

import (
	"math"
	"reflect"
	"strconv"
	"testing"

	"browser/platform"
)

func TestTouchRoundTrip(t *testing.T) {
	ev := platform.TouchEvent{Phase: platform.TouchStart, Changed: 1, Mods: platform.Mods(1), Time: 12345,
		Points: []platform.TouchPoint{{ID: 0, X: 1.5, Y: 2.5, Pressure: 1}, {ID: 3, X: 100, Y: 200, Pressure: 0.5, Radius: 9, Tool: platform.ToolStylus}}}
	b := EncodeTouch(7, ev, true)
	if !IsTouchInput(b) {
		t.Fatal("not touch input")
	}
	in, err := DecodeTouchInput(b)
	if err != nil || in.Op != TouchEvent || in.Seq != 7 || !in.Panning || !reflect.DeepEqual(in.Ev, ev) {
		t.Fatalf("touch: %+v %v", in, err)
	}
	if in, err := DecodeTouchInput(EncodeTap(10, 20, 2)); err != nil || in.Op != TouchTap || in.X != 10 || in.Y != 20 || in.Mods != 2 {
		t.Errorf("tap: %+v %v", in, err)
	}
	if in, err := DecodeTouchInput(EncodeTouchScroll(5, 6, -1.5, 300)); err != nil || in.Op != TouchScroll || in.DX != -1.5 || in.DY != 300 {
		t.Errorf("scroll: %+v %v", in, err)
	}
	for _, h := range []bool{true, false} {
		if in, err := DecodeTouchInput(EncodeTouchHold(h)); err != nil || in.Op != TouchHold || in.Hold != h {
			t.Errorf("hold %v: %+v %v", h, in, err)
		}
	}
	if in, err := DecodeTouchInput(EncodePinch(1.25, 30, 40)); err != nil || in.Op != Pinch || in.Scale != 1.25 || in.FX != 30 || in.FY != 40 {
		t.Errorf("pinch: %+v %v", in, err)
	}
	if in, err := DecodeTouchInput(EncodePinch(1e6, 0, 0)); err != nil || in.Scale != 1e3 {
		t.Errorf("pinch not clamped: %+v %v", in, err)
	}
	if in, err := DecodeTouchInput(EncodePinchEnd()); err != nil || in.Op != PinchEnd {
		t.Errorf("pinch end: %+v %v", in, err)
	}
	if in, err := DecodeTouchInput(EncodeDoubleTap(7, 8)); err != nil || in.Op != DoubleTap || in.FX != 7 || in.FY != 8 {
		t.Errorf("double tap: %+v %v", in, err)
	}
	a := TouchAck{Seq: 9, Prevented: true, Allow: 5, PullRefresh: true}
	if got, err := DecodeTouchAck(a.Encode()); err != nil || got != a {
		t.Errorf("ack: %+v %v", got, err)
	}
	if got, err := DecodeTouchAck(TouchAck{Allow: 0xFF}.Encode()); err != nil || got.Allow != 0xF {
		t.Errorf("ack allow bits not masked: %+v %v", got, err)
	}
	if IsTouchInput(EncodeInput(platform.KeyEvent{Key: "a", Down: true})) {
		t.Error("a key is touch input")
	}
	// what the engine clamps is clamped, so that the tab answers
	odd := platform.TouchEvent{Phase: platform.TouchMove, Changed: -1, Points: []platform.TouchPoint{{X: 1, Y: 1, Pressure: 1.5, Radius: -2}, {ID: 1, Pressure: math.NaN(), Radius: 1e9}}}
	if in, err := DecodeTouchInput(EncodeTouch(2, odd, false)); err != nil || in.Ev.Points[0].Pressure != 1 || in.Ev.Points[0].Radius != 0 ||
		in.Ev.Points[1].Pressure != 0 || in.Ev.Points[1].Radius != maxTouchCoord {
		t.Errorf("clamped: %+v %v", in, err)
	}
	many := make([]platform.TouchPoint, platform.MaxTouchPoints+1)
	if EncodeTouch(1, platform.TouchEvent{Points: many}, false) != nil {
		t.Error("encoded too many fingers")
	}
}

func TestTouchDecodeRejects(t *testing.T) {
	pt := func(f func(*platform.TouchPoint)) []byte {
		p := platform.TouchPoint{ID: 1, X: 10, Y: 10, Pressure: 1}
		f(&p)
		return EncodeTouch(1, platform.TouchEvent{Phase: platform.TouchStart, Points: []platform.TouchPoint{p}}, false)
	}
	bad := map[string][]byte{
		"nan x":       pt(func(p *platform.TouchPoint) { p.X = math.NaN() }),
		"huge y":      pt(func(p *platform.TouchPoint) { p.Y = 1e9 }),
		"negative id": pt(func(p *platform.TouchPoint) { p.ID = -1 }),
		"huge id":     pt(func(p *platform.TouchPoint) { p.ID = 1 << 20 }),
		"tool":        pt(func(p *platform.TouchPoint) { p.Tool = 9 }),
		"phase":       EncodeTouch(1, platform.TouchEvent{Phase: 9}, false),
		"changed":     EncodeTouch(1, platform.TouchEvent{Phase: platform.TouchStart, Changed: 1, Points: []platform.TouchPoint{{Pressure: 1}}}, false),
		"scroll inf":  EncodeTouchScroll(0, 0, math.Inf(1), 0),
		"trailing":    append(EncodeTap(1, 1, 0), 0),
		"short":       EncodeTap(1, 1, 0)[:5],
		"op":          {99},
		"pinch far":   EncodePinch(1, 1e9, 0),
		"pinch end+":  append(EncodePinchEnd(), 0),
		"dtap inf":    EncodeDoubleTap(0, math.Inf(-1)),
	}
	if strconv.IntSize == 64 {
		far := int64(1) << 40
		bad["tap far away"] = EncodeTap(int(far), 0, 0)
	}
	for name, b := range bad {
		if _, err := DecodeTouchInput(b); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
	if _, err := DecodeTouchAck([]byte{1, 2}); err == nil {
		t.Error("short ack decoded")
	}
}

func FuzzDecodeTouchInput(f *testing.F) {
	f.Add(EncodeTouch(1, platform.TouchEvent{Phase: platform.TouchMove, Changed: -1, Points: []platform.TouchPoint{{X: 1, Y: 2, Pressure: 1}}}, true))
	f.Add(EncodeTap(1, 2, 0))
	f.Add(EncodeTouchScroll(1, 2, 3, 4))
	f.Add(EncodePinch(1.1, 2, 3))
	f.Add(EncodeDoubleTap(1, 2))
	f.Fuzz(func(t *testing.T, b []byte) {
		in, err := DecodeTouchInput(b)
		if err == nil && len(in.Ev.Points) > platform.MaxTouchPoints {
			t.Fatal("too many fingers")
		}
	})
}
