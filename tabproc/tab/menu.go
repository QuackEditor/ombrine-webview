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
	w := proto.ContextMenu{Keyboard: m.Keyboard, AnchorX: clampCoord(m.Anchor.X), AnchorY: clampCoord(m.Anchor.Y), ID: m.ID,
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
	t.mux.Notify(proto.KTouchSelection, proto.TouchSelection{Active: s.Active, Start: clampRect(s.Start), End: clampRect(s.End),
		Editable: s.Editable, Password: s.Password, Collapsed: s.Collapsed, CanPaste: s.CanPaste, Text: s.Text}.Encode())
}

// clampCoord, clampRect: within what the browser accepts (the engine
// clamps selection ends there already; a keyboard menu's anchor on a
// tall page may be farther).
func clampCoord(v int) int { return min(max(v, -proto.MaxMenuCoord), proto.MaxMenuCoord) }

func clampRect(r image.Rectangle) image.Rectangle {
	return image.Rect(clampCoord(r.Min.X), clampCoord(r.Min.Y), clampCoord(r.Max.X), clampCoord(r.Max.Y))
}

func (t *tab) currentPage() *engine.Page {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.page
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
	// a new buffer each round: Write queues the bytes without copying
	buf := append(make([]byte, 0, chunk+row), proto.ImageHead{W: w, H: h}.Encode()...)
	for y := range h {
		o := y * img.Stride
		buf = append(buf, img.Pix[o:o+row]...)
		if len(buf) < chunk && y < h-1 {
			continue
		}
		for off := 0; off < len(buf); {
			n := min(len(buf)-off, chunk)
			if _, err := s.Write(buf[off : off+n]); err != nil {
				s.Close(err)
				return
			}
			off += n
		}
		buf = make([]byte, 0, chunk+row)
	}
	s.Close(nil)
}
