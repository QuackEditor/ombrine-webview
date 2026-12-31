package proto

import (
	"image"
	"unicode/utf8"

	"browser/platform"
	"browser/tabproc/wire"
)

// TextInput describes the focused editable of the tab's page to the
// browser's input method (engine.TextInputReport): soft keyboards and
// IME candidate windows. Rects are page device pixels.
type TextInput struct {
	Focused, HasText bool
	FocusSeq         uint64
	Gesture          bool
	State            platform.TextInputState
}

// CaretRect is the caret of the focused editable (engine OnCaretRect).
type CaretRect struct {
	Rect image.Rectangle
	OK   bool
}

func encodeRect(w *wire.Writer, r image.Rectangle) {
	w.U32(uint32(int32(clampCoordInt(r.Min.X))))
	w.U32(uint32(int32(clampCoordInt(r.Min.Y))))
	w.U32(uint32(int32(clampCoordInt(r.Max.X))))
	w.U32(uint32(int32(clampCoordInt(r.Max.Y))))
}

func clampCoordInt(v int) int { return min(max(v, -MaxMenuCoord), MaxMenuCoord) }

func decodeRect(r *wire.Reader) (image.Rectangle, bool) {
	v := [4]int{}
	for i := range v {
		v[i] = int(int32(r.U32()))
		if v[i] < -MaxMenuCoord || v[i] > MaxMenuCoord {
			return image.Rectangle{}, false
		}
	}
	return image.Rect(v[0], v[1], v[2], v[3]), true
}

func (m TextInput) Encode() []byte {
	s := m.State
	if len(s.Text) > platform.MaxTextInputText {
		return nil
	}
	var w wire.Writer
	w.Bool(m.Focused)
	w.Bool(m.HasText)
	w.U64(m.FocusSeq)
	w.Bool(m.Gesture)
	w.U8(uint8(s.Kind))
	w.U8(uint8(s.Action))
	w.Bool(s.Multiline)
	w.Bool(s.NoLearning)
	w.Bool(s.Signed)
	encodeRect(&w, s.Rect)
	encodeRect(&w, s.FieldRect)
	w.Bool(s.FieldKnown)
	w.Bool(s.NoSurroundingText)
	w.Str(s.Text)
	for _, v := range []int{s.TextStart, s.SelStart, s.SelEnd, s.CompStart, s.CompEnd} {
		w.U32(uint32(int32(min(max(v, -1), maxEditOffset))))
	}
	return w.Out()
}

// DecodeTextInput decodes a tab's report: every value within range.
func DecodeTextInput(b []byte) (TextInput, error) {
	r := wire.NewReader(b)
	m := TextInput{Focused: r.Bool(), HasText: r.Bool(), FocusSeq: r.U64(), Gesture: r.Bool()}
	s := &m.State
	s.Kind, s.Action = platform.TextInputKind(r.U8()), platform.TextInputAction(r.U8())
	s.Multiline, s.NoLearning, s.Signed = r.Bool(), r.Bool(), r.Bool()
	var ok1, ok2 bool
	s.Rect, ok1 = decodeRect(r)
	s.FieldRect, ok2 = decodeRect(r)
	s.FieldKnown, s.NoSurroundingText = r.Bool(), r.Bool()
	s.Text = r.Str(platform.MaxTextInputText)
	vs := [5]int{}
	for i := range vs {
		vs[i] = int(int32(r.U32()))
	}
	s.TextStart, s.SelStart, s.SelEnd, s.CompStart, s.CompEnd = vs[0], vs[1], vs[2], vs[3], vs[4]
	if r.Done() != nil || !ok1 || !ok2 || s.Kind > platform.TextInputSearch || s.Action > platform.ActionDone || !utf8.ValidString(s.Text) {
		return TextInput{}, ErrBad
	}
	for _, v := range vs {
		if v < -1 || v > maxEditOffset {
			return TextInput{}, ErrBad
		}
	}
	return m, nil
}

func (m CaretRect) Encode() []byte {
	var w wire.Writer
	encodeRect(&w, m.Rect)
	w.Bool(m.OK)
	return w.Out()
}

func DecodeCaretRect(b []byte) (CaretRect, error) {
	r := wire.NewReader(b)
	rect, ok := decodeRect(r)
	m := CaretRect{Rect: rect, OK: r.Bool()}
	if r.Done() != nil || !ok {
		return CaretRect{}, ErrBad
	}
	return m, nil
}
