package host

import (
	"errors"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// TextInputReport is the focused editable of the tab's page for the
// browser's input method (engine.TextInputReport); rects are page device
// pixels.
type TextInputReport struct {
	Focused, HasText bool
	FocusSeq         uint64
	// Gesture: the focus followed the user's input in the tab (the
	// browser's record, not only the tab's word): a soft keyboard opens.
	Gesture bool
	State   platform.TextInputState
}

// textInput forwards a KTextInput report.
func (t *Tab) textInput(m wire.Msg) {
	r, err := proto.DecodeTextInput(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad text input report"))
		return
	}
	if t.o.OnTextInputState == nil {
		return
	}
	// A keyboard opens for a focus the user caused: the tab's claim
	// counts only right after input the browser delivered.
	gesture := r.Gesture && time.Since(t.lastActivation()) <= activationWindow
	t.o.OnTextInputState(TextInputReport{Focused: r.Focused, HasText: r.HasText, FocusSeq: r.FocusSeq, Gesture: gesture, State: r.State})
}

// caretRect forwards a KCaretRect report.
func (t *Tab) caretRect(m wire.Msg) {
	c, err := proto.DecodeCaretRect(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad caret report"))
		return
	}
	if t.o.OnCaretRect != nil {
		t.o.OnCaretRect(c.Rect, c.OK)
	}
}

// RevealFocusedEditable scrolls the focused editable into view (the soft
// keyboard covered it).
func (t *Tab) RevealFocusedEditable() error {
	return t.Command(proto.Command{Op: proto.CmdRevealEditable})
}
