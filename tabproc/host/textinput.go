package host

import (
	"errors"
	"image"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// TextInputReport is the focused editable of the tab's page for the
// browser's input method (engine.TextInputReport); rects are page device
// pixels, within the tab's viewport.
type TextInputReport struct {
	Focused, HasText bool
	FocusSeq         uint64
	// Gesture: the focus followed the user's input in the tab (the
	// browser's record, not only the tab's word): a soft keyboard opens.
	Gesture bool
	State   platform.TextInputState
}

// The tab's reports reach the browser's input method at most every
// textReportGap, the latest one, and only while the tab is shown: the
// platform input methods queue each one (a flood would back them up).
const textReportGap = 16 * time.Millisecond

type textState struct {
	mu        sync.Mutex
	last      time.Time
	scheduled bool
	ti        *TextInputReport
	caret     *proto.CaretRect
	// usedAct: the user input the last keyboard gesture came from;
	// gestSeq: the focus it was for (its later reports keep it).
	usedAct time.Time
	gestSeq uint64
}

// viewport is the tab's page area, page device pixels.
func (t *Tab) viewport() image.Rectangle {
	t.frameMu.Lock()
	defer t.frameMu.Unlock()
	return image.Rect(0, 0, t.layout.W, t.layout.H)
}

// textInput takes a KTextInput report.
func (t *Tab) textInput(m wire.Msg) {
	r, err := proto.DecodeTextInput(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad text input report"))
		return
	}
	if t.o.OnTextInputState == nil {
		return
	}
	vp := t.viewport()
	r.State.Rect = r.State.Rect.Intersect(vp)
	r.State.FieldRect = r.State.FieldRect.Intersect(vp)
	rep := TextInputReport{Focused: r.Focused, HasText: r.HasText, FocusSeq: r.FocusSeq, State: r.State}
	s := &t.text
	s.mu.Lock()
	// A soft keyboard opens for a focus the user caused: the tab's claim
	// counts only right after input the browser delivered, once per input
	// (the same focus's later reports keep it).
	if !r.Focused || r.FocusSeq != s.gestSeq {
		s.gestSeq = 0 // the focus moved on: its gesture is spent
	}
	if r.Gesture && r.Focused {
		act := t.lastActivation()
		switch {
		case s.gestSeq != 0:
			rep.Gesture = true // the same focus
		case !act.IsZero() && time.Since(act) <= activationWindow && act.After(s.usedAct):
			s.usedAct, s.gestSeq, rep.Gesture = act, r.FocusSeq, true
		}
	}
	if p := s.ti; p != nil && p.Gesture && p.FocusSeq == rep.FocusSeq {
		rep.Gesture = true // not lost by coalescing
	}
	s.ti = &rep
	s.mu.Unlock()
	t.scheduleText()
}

// caretRect takes a KCaretRect report.
func (t *Tab) caretRect(m wire.Msg) {
	c, err := proto.DecodeCaretRect(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad caret report"))
		return
	}
	if t.o.OnCaretRect == nil {
		return
	}
	if c.Rect = c.Rect.Intersect(t.viewport()); c.Rect.Empty() {
		c.OK = false // off the page: no caret to place windows by
	}
	t.text.mu.Lock()
	t.text.caret = &c
	t.text.mu.Unlock()
	t.scheduleText()
}

// scheduleText delivers the pending reports now or after the gap.
func (t *Tab) scheduleText() {
	s := &t.text
	s.mu.Lock()
	if s.scheduled {
		s.mu.Unlock()
		return
	}
	s.scheduled = true
	wait := textReportGap - time.Since(s.last)
	s.mu.Unlock()
	if wait <= 0 {
		t.deliverText()
		return
	}
	time.AfterFunc(wait, t.deliverText)
}

func (t *Tab) deliverText() {
	s := &t.text
	s.mu.Lock()
	ti, c := s.ti, s.caret
	s.ti, s.caret, s.scheduled, s.last = nil, nil, false, time.Now()
	s.mu.Unlock()
	if t.hidden.Load() {
		return // a hidden tab's editable is not the input method's
	}
	// as OnState: never after Close returned (it takes stateMu)
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if t.closed {
		return
	}
	if ti != nil && t.o.OnTextInputState != nil {
		t.o.OnTextInputState(*ti)
	}
	if c != nil && t.o.OnCaretRect != nil {
		t.o.OnCaretRect(c.Rect, c.OK)
	}
}

// RevealFocusedEditable scrolls the focused editable into view (the soft
// keyboard covered it).
func (t *Tab) RevealFocusedEditable() error {
	return t.Command(proto.Command{Op: proto.CmdRevealEditable})
}
