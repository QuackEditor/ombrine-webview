package proto

import (
	"image"

	"browser/platform"
	"browser/tabproc/wire"
)

// The context menu, long press and touch selection of a page in a tab
// process. The tab reports (KContextMenu, KTouchSelection); the browser
// checks the report against what it knows (tabproc/host menu.go), shows
// its own menu or handles, and sends the user's choice back as input
// (ContextCmd, TSelMove, TSelCmd, TSelClear) in KInput, in order with
// the rest.

// Bounds of the menu fields (the engine's own limits, or near).
const (
	MaxMenuCmd     = 32
	MaxMenuArg     = 4 << 10 // engine.ContextCommand's
	maxMenuText    = 4 << 10 // selection, touch selection text
	maxLinkText    = 1 << 10
	maxSpellWord   = 256
	maxSpellLang   = 64
	maxSuggestions = 5
	MaxImagePixels = 32 << 20 // engine maxCopyImagePixels
	// MaxMenuCoord bounds the keyboard menu's anchor and the touch
	// selection's ends: the engine clamps the ends there (they may lie
	// far outside the viewport on a tall page); the tab clamps both.
	MaxMenuCoord = 10_000_000
)

// ContextMenu is engine.ContextMenu on the wire.
type ContextMenu struct {
	Keyboard                                   bool
	AnchorX, AnchorY                           int
	ID                                         uint64
	PageURL, FrameURL, LinkURL, ImageURL       string
	LinkText, Selection                        string
	ImageLoaded, Editable                      bool
	CanCut, CanCopy, CanPaste, CanDelete       bool
	CanSelectAll, CanUndo, CanRedo             bool
	HasMedia, MediaVideo, MediaLoop, MediaCtrl bool
	MediaURL                                   string
	Misspelled, SpellLang                      string
	Suggestions                                []string
}

func (m ContextMenu) Encode() []byte {
	var w wire.Writer
	w.Bool(m.Keyboard)
	w.I64(int64(m.AnchorX))
	w.I64(int64(m.AnchorY))
	w.U64(m.ID)
	for _, s := range []string{m.PageURL, m.FrameURL, m.LinkURL, m.ImageURL, m.MediaURL} {
		w.Str(clip(s, maxURL))
	}
	w.Str(clip(m.LinkText, maxLinkText))
	w.Str(clip(m.Selection, maxMenuText))
	for _, b := range []bool{m.ImageLoaded, m.Editable, m.CanCut, m.CanCopy, m.CanPaste, m.CanDelete,
		m.CanSelectAll, m.CanUndo, m.CanRedo, m.HasMedia, m.MediaVideo, m.MediaLoop, m.MediaCtrl} {
		w.Bool(b)
	}
	w.Str(clip(m.Misspelled, maxSpellWord))
	w.Str(clip(m.SpellLang, maxSpellLang))
	n := min(len(m.Suggestions), maxSuggestions)
	w.U8(uint8(n))
	for _, s := range m.Suggestions[:n] {
		w.Str(clip(s, maxSpellWord))
	}
	return w.Out()
}

func DecodeContextMenu(b []byte) (ContextMenu, error) {
	r := wire.NewReader(b)
	var m ContextMenu
	m.Keyboard = r.Bool()
	ax, ay := r.I64(), r.I64()
	m.ID = r.U64()
	for _, p := range []*string{&m.PageURL, &m.FrameURL, &m.LinkURL, &m.ImageURL, &m.MediaURL} {
		*p = r.Str(maxURL)
	}
	m.LinkText = r.Str(maxLinkText)
	m.Selection = r.Str(maxMenuText)
	for _, p := range []*bool{&m.ImageLoaded, &m.Editable, &m.CanCut, &m.CanCopy, &m.CanPaste, &m.CanDelete,
		&m.CanSelectAll, &m.CanUndo, &m.CanRedo, &m.HasMedia, &m.MediaVideo, &m.MediaLoop, &m.MediaCtrl} {
		*p = r.Bool()
	}
	m.Misspelled = r.Str(maxSpellWord)
	m.SpellLang = r.Str(maxSpellLang)
	n := int(r.U8())
	if n > maxSuggestions {
		return ContextMenu{}, ErrBad
	}
	for range n {
		m.Suggestions = append(m.Suggestions, r.Str(maxSpellWord))
	}
	if r.Done() != nil || m.ID == 0 || ax < -MaxMenuCoord || ax > MaxMenuCoord || ay < -MaxMenuCoord || ay > MaxMenuCoord {
		return ContextMenu{}, ErrBad
	}
	m.AnchorX, m.AnchorY = int(ax), int(ay)
	return m, nil
}

// TouchSelection is engine.TouchSelection on the wire.
type TouchSelection struct {
	Active                                  bool
	Start, End                              image.Rectangle
	Editable, Password, Collapsed, CanPaste bool
	Text                                    string
}

func (s TouchSelection) Encode() []byte {
	var w wire.Writer
	for _, b := range []bool{s.Active, s.Editable, s.Password, s.Collapsed, s.CanPaste} {
		w.Bool(b)
	}
	for _, r := range []image.Rectangle{s.Start, s.End} {
		w.I64(int64(r.Min.X))
		w.I64(int64(r.Min.Y))
		w.I64(int64(r.Max.X))
		w.I64(int64(r.Max.Y))
	}
	w.Str(clip(s.Text, maxMenuText))
	return w.Out()
}

func DecodeTouchSelection(b []byte) (TouchSelection, error) {
	r := wire.NewReader(b)
	var s TouchSelection
	for _, p := range []*bool{&s.Active, &s.Editable, &s.Password, &s.Collapsed, &s.CanPaste} {
		*p = r.Bool()
	}
	ok := true
	rect := func() image.Rectangle {
		var v [4]int64
		for i := range v {
			v[i] = r.I64()
			// the ends may lie far outside the viewport (MaxMenuCoord)
			ok = ok && v[i] >= -MaxMenuCoord && v[i] <= MaxMenuCoord
		}
		return image.Rect(int(v[0]), int(v[1]), int(v[2]), int(v[3]))
	}
	s.Start, s.End = rect(), rect()
	s.Text = r.Str(maxMenuText)
	if r.Done() != nil || !ok {
		return TouchSelection{}, ErrBad
	}
	if s.Password {
		s.Text = "" // as the engine: no text from a password field
	}
	return s, nil
}

// EncodeLongPress is a long press (LongPress input), numbered: the tab
// answers with a LongPressAck.
func EncodeLongPress(seq uint64, x, y int, mods platform.Mods) []byte {
	var w wire.Writer
	w.U8(inLongPress)
	w.U64(seq)
	w.I64(int64(x))
	w.I64(int64(y))
	w.U32(uint32(mods))
	return w.Out()
}

// LongPressAck is what a long press did (engine.TouchPress).
type LongPressAck struct {
	Seq    uint64
	Result uint8
}

func (a LongPressAck) Encode() []byte {
	var w wire.Writer
	w.U64(a.Seq)
	w.U8(a.Result)
	return w.Out()
}

func DecodeLongPressAck(b []byte) (LongPressAck, error) {
	r := wire.NewReader(b)
	a := LongPressAck{Seq: r.U64(), Result: r.U8()}
	if r.Done() != nil || a.Result > MaxTouchPress {
		return LongPressAck{}, ErrBad
	}
	return a, nil
}

// MaxTouchPress bounds KLongPressAck's answer (engine.TouchPressEditable).
const MaxTouchPress = 3

// EncodeContextCmd is a context menu command (ContextCmd).
func EncodeContextCmd(id uint64, cmd, arg string) []byte {
	if id == 0 || cmd == "" || len(cmd) > MaxMenuCmd || len(arg) > MaxMenuArg {
		return nil
	}
	var w wire.Writer
	w.U8(inContextCmd)
	w.U64(id)
	w.Str(cmd)
	w.Str(arg)
	return w.Out()
}

// EncodeTSelMove moves a touch selection handle.
func EncodeTSelMove(handle, x, y int, begin bool) []byte {
	if handle < 0 || handle > 1 {
		return nil
	}
	var w wire.Writer
	w.U8(inTSelMove)
	w.U8(uint8(handle))
	w.I64(int64(x))
	w.I64(int64(y))
	w.Bool(begin)
	return w.Out()
}

// EncodeTSelCmd runs a command on the touch selection.
func EncodeTSelCmd(cmd string) []byte {
	if cmd == "" || len(cmd) > MaxMenuCmd {
		return nil
	}
	var w wire.Writer
	w.U8(inTSelCmd)
	w.Str(cmd)
	return w.Out()
}

// EncodeTSelClear ends the touch selection.
func EncodeTSelClear(collapse bool) []byte {
	var w wire.Writer
	w.U8(inTSelClear)
	w.Bool(collapse)
	return w.Out()
}

// ImageHead starts KContextImage's stream: the image size (0 by 0: none);
// W*H*4 bytes of RGBA follow.
type ImageHead struct{ W, H int }

func (h ImageHead) Encode() []byte {
	var w wire.Writer
	w.U32(uint32(h.W))
	w.U32(uint32(h.H))
	return w.Out()
}

func DecodeImageHead(b []byte) (ImageHead, error) {
	r := wire.NewReader(b)
	h := ImageHead{W: int(r.U32()), H: int(r.U32())}
	// each side first: two 32-bit sides overflow an int64 product
	if r.Done() != nil || h.W < 0 || h.H < 0 || h.W > MaxImagePixels || h.H > MaxImagePixels || (h.W == 0) != (h.H == 0) || int64(h.W)*int64(h.H) > MaxImagePixels {
		return ImageHead{}, ErrBad
	}
	return h, nil
}

// EncodeMenuID is KContextImage's payload.
func EncodeMenuID(id uint64) []byte {
	var w wire.Writer
	w.U64(id)
	return w.Out()
}

func DecodeMenuID(b []byte) (uint64, error) {
	r := wire.NewReader(b)
	id := r.U64()
	if r.Done() != nil || id == 0 {
		return 0, ErrBad
	}
	return id, nil
}
