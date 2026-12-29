package x11

import (
	"errors"
	"fmt"
	"math"
	"os"

	"browser/platform/internal/ptypes"
)

// XInput 2.1 smooth scrolling. Raw motion events on the root carry the
// scroll axes of touchpads and high-resolution wheels as relative values,
// and leave the window's core pointer events alone (selecting XInput2
// motion on the window would replace them). Subscribe only while the
// pointer is inside. The server emulates wheel clicks for the same movement;
// those are dropped. Clicks without axis movement (old drivers, XTEST,
// VNC) scroll as before.
//
// The reader goroutine turns the variable-length events into 32-byte
// queue entries: byte 0 is evGenericEvent, byte 1 the kind (xiEntry*),
// bytes 2-3 the source, 4-7 the server time, 8-15 and 16-23 the float64
// bits of the signed scroll units (positive: right, down), byte 24 the
// axes and precision of the sample.

const (
	xiOpSelectEvents = 46
	xiOpQueryVersion = 47
	xiOpQueryDevice  = 48

	xiAllDevices       = 0
	xiAllMasterDevices = 1

	xiEvDeviceChanged    = 1
	xiEvHierarchyChanged = 11
	xiEvRawMotion        = 17
	xiRawEmulated        = 1 << 16

	xiClassScroll      = 3
	xiScrollHorizontal = 2

	xiEntryScroll  = 1 // scroll movement
	xiEntryDevices = 2 // the devices changed: read their axes again

	// xiMaxEvent bounds the variable part of an event we look at.
	xiMaxEvent = 64 << 10
	// xiMaxNotches bounds one movement: more is a bogus value.
	xiMaxNotches = 50
	xiHorizontal = 1
	xiVertical   = 2
	xiPrecise    = 4
	// A continuous gesture can include an exact whole unit. Treat it
	// like the preceding fractions for 120 ms on the same device.
	xiGestureMS   = 120
	xiGestureStep = 64
)

// xiAxis is a scroll axis of a device.
type xiAxis struct {
	number     int // valuator number
	horizontal bool
	increment  float64 // axis units per wheel notch, not 0
}

// xiState is what the reader needs to decode events. It is immutable: a
// device change installs a new one.
type xiState struct {
	major byte
	axes  map[uint16][]xiAxis // by device id; empty for devices without
}

// smoothState belongs to the event goroutine.
type smoothState struct {
	inside bool // the pointer is in the window, at x, y
	x, y   int
	mods   ptypes.Mods
	source uint16
	flags  byte
	time   uint32 // server time of the last movement in this window
}

func xinput2Wanted() bool { return os.Getenv("BROWSER_USE_XINPUT2") != "0" }

// enableXInput2 negotiates XInput 2.1 or later, selects the events and
// reads the devices' scroll axes.
func (c *conn) enableXInput2() error {
	e, err := c.queryExtension("XInputExtension")
	if err != nil {
		return err
	}
	if !e.present {
		return errors.New("the server has no XInput extension")
	}
	data, err := c.roundTrip(newReq(e.major, xiOpQueryVersion, 4).u16(2).u16(2))
	if err != nil {
		return err
	}
	if len(data) < 12 {
		return errors.New("short XIQueryVersion reply")
	}
	if ma, mi := le.Uint16(data[8:]), le.Uint16(data[10:]); ma < 2 || (ma == 2 && mi < 1) {
		return fmt.Errorf("the server has XInput %d.%d, 2.1 is needed", ma, mi)
	}
	// From here on the reader reports device changes, so that none is
	// missed between selecting the events and reading the devices.
	c.xi.Store(&xiState{major: e.major})
	r := newReq(e.major, xiOpSelectEvents, 24).u32(c.screen.Root).u16(2 /* masks */).zero(2).
		// Hierarchy events can be selected for all devices only.
		u16(xiAllDevices).u16(1 /* mask words */).u32(1 << xiEvHierarchyChanged).
		u16(xiAllMasterDevices).u16(1).u32(1 << xiEvDeviceChanged)
	ck, err := c.sendChecked(r, nil)
	if err == nil {
		err = checkedResult(c.wait(ck))
	}
	if err == nil {
		err = c.reloadScrollAxes()
	}
	if err != nil {
		c.xi.Store(nil)
	}
	return err
}

// reloadScrollAxes reads the scroll axes of all devices (not on the
// reader goroutine).
func (c *conn) reloadScrollAxes() error {
	st := c.xi.Load()
	if st == nil {
		return nil
	}
	data, err := c.roundTrip(newReq(st.major, xiOpQueryDevice, 4).u16(xiAllDevices).zero(2))
	if err != nil {
		return err
	}
	c.xi.Store(&xiState{major: st.major, axes: parseScrollAxes(data)})
	return nil
}

// fp3232 reads an XInput2 fixed-point number (8 bytes).
func fp3232(b []byte) float64 {
	return float64(int32(le.Uint32(b))) + float64(le.Uint32(b[4:]))/(1<<32)
}

// parseScrollAxes returns the scroll axes in an XIQueryDevice reply.
func parseScrollAxes(m []byte) map[uint16][]xiAxis {
	out := map[uint16][]xiAxis{}
	if len(m) < 32 {
		return out
	}
	b := m[32:]
	for n := int(le.Uint16(m[8:])); n > 0 && len(b) >= 12; n-- {
		id := le.Uint16(b)
		classes := int(le.Uint16(b[6:]))
		nameLen := int(le.Uint16(b[8:]))
		skip := 12 + nameLen + pad4(nameLen)
		if len(b) < skip {
			break
		}
		b = b[skip:]
		var axes []xiAxis
		for ; classes > 0; classes-- {
			if len(b) < 4 {
				return out
			}
			size := 4 * int(le.Uint16(b[2:]))
			if size < 4 || size > len(b) {
				return out
			}
			if le.Uint16(b) == xiClassScroll && size >= 24 {
				a := xiAxis{number: int(le.Uint16(b[6:])), horizontal: le.Uint16(b[8:]) == xiScrollHorizontal,
					increment: fp3232(b[16:])}
				if a.increment != 0 {
					axes = append(axes, a)
				}
			}
			b = b[size:]
		}
		out[id] = axes
	}
	return out
}

// queueEntry converts a generic event of the extension (header and
// variable part) to a queue entry; ok is false if it is of no interest.
func (st *xiState) queueEntry(hdr *[32]byte, body []byte) (ev [32]byte, ok bool) {
	ev[0] = evGenericEvent
	switch le.Uint16(hdr[8:]) {
	case xiEvDeviceChanged, xiEvHierarchyChanged:
		ev[1] = xiEntryDevices
		return ev, true
	case xiEvRawMotion:
		// XI2 "Smooth scrolling": the server emulates in both directions.
		// Leave motion synthesized from a button to the core button path.
		if le.Uint32(hdr[24:])&xiRawEmulated != 0 {
			return ev, false
		}
		dx, dy, ok := st.rawScroll(hdr, body)
		if !ok {
			return ev, false
		}
		ev[1] = xiEntryScroll
		copy(ev[2:4], hdr[20:22])
		copy(ev[4:8], hdr[12:16])
		if dx != 0 {
			ev[24] |= xiHorizontal
		}
		if dy != 0 {
			ev[24] |= xiVertical
		}
		if dx != math.Trunc(dx) || dy != math.Trunc(dy) {
			ev[24] |= xiPrecise
		}
		putScroll(&ev, dx, dy)
		return ev, true
	}
	return ev, false
}

// rawScroll returns the scroll distance in fractional wheel units.
func (st *xiState) rawScroll(hdr *[32]byte, body []byte) (dx, dy float64, ok bool) {
	axes, known := st.axes[le.Uint16(hdr[20:])] // the physical device
	if !known {
		axes = st.axes[le.Uint16(hdr[10:])] // its master pointer
	}
	maskLen := 4 * int(le.Uint16(hdr[22:]))
	if len(axes) == 0 || len(body) < maskLen {
		return 0, 0, false
	}
	mask, values := body[:maskLen], body[maskLen:]
	for bit := 0; bit < 8*maskLen; bit++ {
		if mask[bit/8]&(1<<(bit%8)) == 0 {
			continue
		}
		if len(values) < 8 {
			break
		}
		v := fp3232(values)
		values = values[8:]
		for _, a := range axes {
			if a.number != bit {
				continue
			}
			notches := v / a.increment
			if notches == 0 || math.Abs(notches) > xiMaxNotches {
				continue
			}
			if a.horizontal {
				dx += notches
			} else {
				dy += notches
			}
			ok = true
		}
	}
	return dx, dy, ok
}

func putScroll(ev *[32]byte, dx, dy float64) {
	le.PutUint64(ev[8:], math.Float64bits(dx))
	le.PutUint64(ev[16:], math.Float64bits(dy))
}

func getScroll(ev *[32]byte) (dx, dy float64) {
	return math.Float64frombits(le.Uint64(ev[8:])), math.Float64frombits(le.Uint64(ev[16:]))
}

// mergeXI merges ev into last, the newest queue entry, if both are
// XInput2 entries of the same kind.
func mergeXI(last, ev *[32]byte) bool {
	if last[0] != evGenericEvent || ev[0] != evGenericEvent || last[1] != ev[1] {
		return false
	}
	if ev[1] == xiEntryScroll {
		if le.Uint16(last[2:]) != le.Uint16(ev[2:]) || last[24] != ev[24] ||
			le.Uint32(ev[4:])-le.Uint32(last[4:]) >= xiGestureMS {
			return false
		}
		dx, dy := getScroll(last)
		ex, ey := getScroll(ev)
		copy(last[4:8], ev[4:8])
		putScroll(last, dx+ex, dy+ey)
	}
	return true
}

// scrollPointer notes core pointer state and avoids waking every browser
// window on every mouse movement anywhere on the display.
func (w *Window) scrollPointer(inside bool, x, y int, mods ptypes.Mods) {
	s := &w.smooth
	s.x, s.y, s.mods = x, y, mods
	if inside == s.inside {
		return
	}
	s.inside, s.flags = inside, 0
	if st := w.c.xi.Load(); st != nil {
		mask := uint32(1 << xiEvDeviceChanged)
		if inside {
			mask |= 1 << xiEvRawMotion
		}
		w.c.sendVoid(newReq(st.major, xiOpSelectEvents, 16).u32(w.c.screen.Root).u16(1).zero(2).
			u16(xiAllMasterDevices).u16(1).u32(mask))
	}
}

// A compatibility click shares the movement's timestamp and native
// axis, before Shift translates vertical motion to horizontal.
func (s *smoothState) emulated(t uint32, button byte) bool {
	axis := byte(xiVertical)
	if button >= 6 {
		axis = xiHorizontal
	}
	return s.time == t && s.flags&axis != 0
}

// handleXI handles an XInput2 queue entry (event goroutine).
func (w *Window) handleXI(ev [32]byte) {
	switch ev[1] {
	case xiEntryDevices:
		if err := w.c.reloadScrollAxes(); err != nil {
			w.c.logf("x11: reading the scroll axes: %v", err)
		}
	case xiEntryScroll:
		s := &w.smooth
		ww, wh := w.Size()
		if !s.inside || s.x < 0 || s.y < 0 || s.x >= ww || s.y >= wh {
			return
		}
		source, t, flags := le.Uint16(ev[2:]), le.Uint32(ev[4:]), ev[24]
		if source == s.source && t-s.time < xiGestureMS {
			flags |= s.flags & xiPrecise
		}
		s.source, s.time, s.flags = source, t, flags
		dx, dy := getScroll(&ev)
		step := float64(wheelStep)
		precise := flags&xiPrecise != 0
		if precise {
			step = xiGestureStep
		}
		if s.mods&ptypes.ModShift != 0 {
			// Shift takes the stronger axis. Sideways noise must not
			// turn a horizontal gesture back into a vertical scroll.
			if math.Abs(dy) > math.Abs(dx) {
				dx = dy
			}
			dy = 0
		}
		we := ptypes.WheelEvent{X: s.x, Y: s.y, DeltaMode: ptypes.DeltaPixel, Mods: s.mods, Precise: precise}
		we.DX, we.DY = dx*step, dy*step
		if we.DX != 0 || we.DY != 0 {
			w.emit(we)
		}
	}
}
