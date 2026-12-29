package ui

// The context menu, long press and touch selection of a page in a tab
// process (tabproc/host menu.go): the tab's reports come back as the
// engine's types, for the same menu and selection handles.

import (
	"image"
	"sync/atomic"

	"browser/engine"
	"browser/platform"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// remoteMenu is a context menu shown for a tab process: the tab's own ID
// for it, and the browser's record of its document.
type remoteMenu struct {
	tab    *host.Tab
	id     uint64
	opener host.Opener
}

// remoteMenuIDs numbers the menus of every page in a tab process: a menu of
// an ended process never reaches its successor's menu of the same tab
// ID.
var remoteMenuIDs atomic.Uint64

// maxMenus bounds the menus a page remembers (one is shown at a time).
const maxMenus = 8

// live reports whether gen is the running tab process.
func (p *remotePage) live(gen uint64) (*host.Tab, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tab, gen == p.tabGen && !p.closed && p.crashed == nil
}

func (p *remotePage) contextMenu(gen uint64, w proto.ContextMenu, o host.Opener) {
	t, ok := p.live(gen)
	if p.cfg.OnContextMenu == nil || !ok || t == nil {
		return
	}
	id := remoteMenuIDs.Add(1)
	p.mu.Lock()
	if gen != p.tabGen || p.closed || p.crashed != nil {
		p.mu.Unlock() // ended meanwhile
		return
	}
	if p.menus == nil {
		p.menus = map[uint64]remoteMenu{}
	}
	for k := range p.menus {
		if len(p.menus) < maxMenus {
			break
		}
		if k <= id-maxMenus {
			delete(p.menus, k)
		}
	}
	p.menus[id] = remoteMenu{tab: t, id: w.ID, opener: o}
	p.mu.Unlock()
	m := engine.ContextMenu{Keyboard: w.Keyboard, Anchor: image.Pt(w.AnchorX, w.AnchorY), ID: id,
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

// menu returns the menu id of the running tab process.
func (p *remotePage) menu(id uint64) (remoteMenu, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.menus[id]
	return m, ok && m.tab == p.tab && p.crashed == nil && !p.closed
}

// menuOpener returns the browser's record of the document of t's menu
// m when t's page is in a tab process (nil otherwise: an engine page of
// this process set m.FrameURL itself).
func menuOpener(t *tab, m engine.ContextMenu) *openerRef {
	if p, ok := t.page.(*remotePage); ok {
		if rm, ok := p.menu(m.ID); ok {
			return &openerRef{opener: rm.opener}
		}
		// an ended process's menu: its URL gives no authority
		return &openerRef{opener: host.OpenerFromURL("")}
	}
	return nil
}

// menuTabRequest is the new tab for u chosen in t's menu m, with the
// opener's authority.
func menuTabRequest(t *tab, m engine.ContextMenu, u string) engine.NewTabRequest {
	r := engine.NewTabRequest{URL: u, Initiator: m.FrameURL}
	if o := menuOpener(t, m); o != nil {
		r.Opener = o
		if o.opener.Opaque() {
			r.Initiator = "about:blank"
		}
	}
	return r
}

func (p *remotePage) touchSelection(gen uint64, s proto.TouchSelection) {
	if p.cfg.OnTouchSelection == nil {
		return
	}
	p.selMu.Lock() // no endMenus between the check and the report
	defer p.selMu.Unlock()
	p.mu.Lock()
	live := gen == p.tabGen && !p.closed && p.crashed == nil
	if live {
		p.selShown = s.Active
	}
	p.mu.Unlock()
	if !live {
		return
	}
	p.cfg.OnTouchSelection(engine.TouchSelection{Active: s.Active, Start: s.Start, End: s.End, Editable: s.Editable,
		Password: s.Password, Collapsed: s.Collapsed, CanPaste: s.CanPaste, Text: s.Text})
}

// endMenus forgets the menus and hides the touch selection: the tab
// process ended, restarted or the page closed.
func (p *remotePage) endMenus() {
	p.selMu.Lock()
	defer p.selMu.Unlock()
	p.mu.Lock()
	p.menus = nil
	shown := p.selShown
	p.selShown = false
	p.mu.Unlock()
	if shown && p.cfg.OnTouchSelection != nil {
		p.cfg.OnTouchSelection(engine.TouchSelection{})
	}
}

func (p *remotePage) ContextCommand(id uint64, cmd, arg string) {
	if m, ok := p.menu(id); ok {
		m.tab.ContextCommand(m.id, cmd, arg)
	}
}

// ContextImage calls fn with the menu's image (nil if none), on its own
// goroutine.
func (p *remotePage) ContextImage(id uint64, fn func(*image.RGBA)) {
	if fn == nil {
		return
	}
	m, ok := p.menu(id)
	go func() {
		if !ok {
			fn(nil)
			return
		}
		img, err := m.tab.ContextImage(m.id)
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
