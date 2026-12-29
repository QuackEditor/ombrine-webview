package tab

import (
	"image"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// The page's context menu and touch selection go to the browser, which
// shows its own (proto/menu.go).

func (t *tab) contextMenu(m engine.ContextMenu) {
	w := proto.ContextMenu{Keyboard: m.Keyboard, AnchorX: m.Anchor.X, AnchorY: m.Anchor.Y, ID: m.ID,
		PageURL: m.PageURL, FrameURL: m.FrameURL, LinkURL: m.LinkURL, ImageURL: m.ImageURL,
		LinkText: m.LinkText, Selection: m.Selection, ImageLoaded: m.ImageLoaded, Editable: m.Editable,
		CanCut: m.CanCut, CanCopy: m.CanCopy, CanPaste: m.CanPaste, CanDelete: m.CanDelete,
		CanSelectAll: m.CanSelectAll, CanUndo: m.CanUndo, CanRedo: m.CanRedo,
		Misspelled: m.Misspelled, SpellLang: m.SpellLang, Suggestions: m.Suggestions}
	if md := m.Media; md != nil {
		w.HasMedia, w.MediaVideo, w.MediaURL, w.MediaLoop, w.MediaCtrl = true, md.Video, md.URL, md.Loop, md.Controls
	}
	t.mux.Notify(proto.KContextMenu, w.Encode())
}

func (t *tab) touchSelection(s engine.TouchSelection) {
	t.mux.Notify(proto.KTouchSelection, proto.TouchSelection{Active: s.Active, Start: s.Start, End: s.End,
		Editable: s.Editable, Password: s.Password, Collapsed: s.Collapsed, CanPaste: s.CanPaste, Text: s.Text}.Encode())
}

func (t *tab) currentPage() *engine.Page {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.page
}

// longPress answers KLongPress with what the press did; the page answers
// on its own loop, so the mux goroutine does not wait.
func (t *tab) longPress(b []byte, r wire.Responder) {
	x, y, mods, err := proto.DecodeLongPress(b)
	p := t.currentPage()
	if err != nil || p == nil {
		r.Reply(proto.KLongPress, []byte{byte(engine.TouchPressNone)})
		return
	}
	ch := p.TouchLongPress(x, y, mods)
	go func() { r.Reply(proto.KLongPress, []byte{byte(<-ch)}) }()
}

// contextImage streams the menu's image (Copy image): its ImageHead,
// then the RGBA rows.
func (t *tab) contextImage(b []byte, r wire.Responder) {
	id, err := proto.DecodeMenuID(b)
	p := t.currentPage()
	if err != nil || p == nil {
		go sendImage(r, nil)
		return
	}
	p.ContextImage(id, func(img *image.RGBA) {
		go sendImage(r, img) // not on the page's loop
	})
}

func sendImage(r wire.Responder, img *image.RGBA) {
	s := r.Stream()
	if img == nil || img.Rect.Empty() || int64(img.Rect.Dx())*int64(img.Rect.Dy()) > proto.MaxImagePixels {
		s.Write(proto.ImageHead{}.Encode())
		s.Close(nil)
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	const chunk = 64 << 10
	row := w * 4
	buf := append(make([]byte, 0, chunk+row), proto.ImageHead{W: w, H: h}.Encode()...)
	for y := range h {
		o := y * img.Stride
		buf = append(buf, img.Pix[o:o+row]...)
		if len(buf) < chunk && y < h-1 {
			continue
		}
		for len(buf) > 0 {
			n := min(len(buf), chunk)
			if _, err := s.Write(buf[:n]); err != nil {
				s.Close(err)
				return
			}
			buf = buf[n:]
		}
		buf = buf[:0]
	}
	s.Close(nil)
}
