package tab

import (
	"image"

	"browser/engine"
	"browser/tabproc/proto"
)

// The focused editable for the browser's input method (IME candidate
// windows, soft keyboards).

func (t *tab) textInput(r engine.TextInputReport) {
	if b := (proto.TextInput{Focused: r.Focused, HasText: r.HasText, FocusSeq: r.FocusSeq, Gesture: r.Gesture, State: r.State}).Encode(); b != nil {
		t.mux.Notify(proto.KTextInput, b)
	}
}

func (t *tab) caretRect(r image.Rectangle, ok bool) {
	t.mux.Notify(proto.KCaretRect, proto.CaretRect{Rect: r, OK: ok}.Encode())
}
