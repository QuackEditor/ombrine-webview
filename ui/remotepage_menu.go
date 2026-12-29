package ui

// The context menu, long press and touch selection of a page in a tab
// process (tabproc/host menu.go): the tab's reports come back as the
// engine's types, for the same menu and selection handles.

import (
	"image"

	"browser/engine"
	"browser/platform"
	"browser/tabproc/proto"
)

func (p *remotePage) contextMenu(w proto.ContextMenu) {
	if p.cfg.OnContextMenu == nil || p.isCrashed() {
		return
	}
	m := engine.ContextMenu{Keyboard: w.Keyboard, Anchor: image.Pt(w.AnchorX, w.AnchorY), ID: w.ID,
		PageURL: w.PageURL, FrameURL: w.FrameURL, LinkURL: w.LinkURL, LinkText: w.LinkText,
		ImageURL: w.ImageURL, ImageLoaded: w.ImageLoaded, Selection: w.Selection, Editable: w.Editable,
		CanCut: w.CanCut, CanCopy: w.CanCopy, CanPaste: w.CanPaste, CanDelete: w.CanDelete,
		CanSelectAll: w.CanSelectAll, CanUndo: w.CanUndo, CanRedo: w.CanRedo,
		Misspelled: w.Misspelled, Suggestions: w.Suggestions, SpellLang: w.SpellLang}
	if w.HasMedia {
		m.Media = &engine.MediaMenu{Video: w.MediaVideo, URL: w.MediaURL, Loop: w.MediaLoop, Controls: w.MediaCtrl}
	}
	p.cfg.OnContextMenu(m)
}

func (p *remotePage) touchSelection(s proto.TouchSelection) {
	if p.cfg.OnTouchSelection != nil {
		p.cfg.OnTouchSelection(engine.TouchSelection{Active: s.Active, Start: s.Start, End: s.End, Editable: s.Editable,
			Password: s.Password, Collapsed: s.Collapsed, CanPaste: s.CanPaste, Text: s.Text})
	}
}

func (p *remotePage) ContextCommand(id uint64, cmd, arg string) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.ContextCommand(id, cmd, arg)
	}
}

// ContextImage calls fn with the menu's image (nil if none), on its own
// goroutine.
func (p *remotePage) ContextImage(id uint64, fn func(*image.RGBA)) {
	if fn == nil {
		return
	}
	t := p.current()
	go func() {
		if t == nil || p.isCrashed() {
			fn(nil)
			return
		}
		img, err := t.ContextImage(id)
		if err != nil {
			img = nil
		}
		fn(img)
	}()
}

func (p *remotePage) TouchLongPress(x, y int, mods platform.Mods) <-chan engine.TouchPress {
	ch := make(chan engine.TouchPress, 1)
	t := p.current()
	if t == nil || p.isCrashed() {
		ch <- engine.TouchPressNone
		return ch
	}
	in := t.LongPress(x, y, mods)
	go func() { ch <- engine.TouchPress(<-in) }()
	return ch
}

func (p *remotePage) TouchSelectionMove(handle int, x, y int, begin bool) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.TouchSelectionMove(handle, x, y, begin)
	}
}

func (p *remotePage) TouchSelectionCommand(cmd string) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.TouchSelectionCommand(cmd)
	}
}

func (p *remotePage) TouchSelectionClear(collapse bool) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.TouchSelectionClear(collapse)
	}
}
