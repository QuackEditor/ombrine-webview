package ui

// The input method for a page in a tab process: the tab reports the
// focused editable and its caret (IME candidate windows, soft keyboards);
// compositions and soft keyboard edits go to it as input events.

import (
	"image"

	"browser/engine"
	"browser/tabproc/host"
)

func (p *remotePage) textInputState(r host.TextInputReport) {
	if f := p.cfg.OnTextInputState; f != nil {
		f(engine.TextInputReport{Focused: r.Focused, HasText: r.HasText, FocusSeq: r.FocusSeq, Gesture: r.Gesture, State: r.State})
	}
}

func (p *remotePage) caretRect(r image.Rectangle, ok bool) {
	if f := p.cfg.OnCaretRect; f != nil {
		f(r, ok)
	}
}

// RevealFocusedEditable scrolls the focused editable into view.
func (p *remotePage) RevealFocusedEditable() {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.RevealFocusedEditable()
	}
}
