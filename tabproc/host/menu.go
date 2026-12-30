package host

// The page's context menu, long press and touch selection
// (proto/menu.go). The tab says a menu opened and what is under it; the
// browser shows a menu only when the user just asked for one (a right
// click, the menu key or a long press it sent itself), with the
// addresses it can check replaced by its own records, and sends the
// user's choice back.

import (
	"context"
	"errors"
	"image"
	"io"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

const (
	// menuWindow: how long after the user's request a busy page may still
	// open its menu (one menu per request).
	menuWindow = 5 * time.Second
	// longPressWait bounds waiting for the page's answer to a long press.
	longPressWait = 5 * time.Second
	// imageWait bounds receiving a copied image.
	imageWait = 30 * time.Second
	// maxLongPresses bounds long presses awaiting the tab's answer.
	maxLongPresses = 16
)

type menuState struct {
	mu        sync.Mutex
	asked     time.Time // last right click, menu key or long press sent
	used      bool      // a menu opened since
	longPress bool      // a long press was sent to this document (touch selections follow one)
	selActive bool      // the UI shows a touch selection of the tab
	seq       uint64    // long presses sent
	pending   map[uint64]chan uint8
}

// noteMenuInput records the input that opens a context menu in the
// engine: the right button (the menu opens on its release), the menu
// key and F10 (Shift+F10).
func (t *Tab) noteMenuInput(ev platform.Event) {
	ask := false
	switch e := ev.(type) {
	case platform.MouseEvent:
		ask = e.Button == platform.ButtonRight && (e.Kind == platform.MouseDown || e.Kind == platform.MouseUp)
	case platform.KeyEvent:
		// the engine's shortcut (engine/controls.go): Shift, no other
		// accelerator
		m := e.Mods
		ask = e.Down && !e.Repeat && (e.Key == "ContextMenu" || e.Key == "F10") &&
			m&platform.ModShift != 0 && m&(platform.ModCtrl|platform.ModMeta|platform.ModAlt) == 0
	}
	if ask {
		t.menuAsked(false)
	}
}

func (t *Tab) menuAsked(longPress bool) {
	t.menu.mu.Lock()
	t.menu.asked, t.menu.used = time.Now(), false
	t.menu.longPress = t.menu.longPress || longPress
	t.menu.mu.Unlock()
}

// contextMenu checks the tab's report and passes it to the UI, with the
// browser's record of the document the menu is for.
func (t *Tab) contextMenu(m proto.ContextMenu) {
	t.menu.mu.Lock()
	ok := !t.menu.used && !t.menu.asked.IsZero() && time.Since(t.menu.asked) <= menuWindow
	if ok {
		t.menu.used = true
	}
	t.menu.mu.Unlock()
	if !ok || t.o.OnContextMenu == nil {
		return // not asked for: a page cannot open the browser's menu by itself
	}
	top, ok := t.net.Docs.Top()
	if !ok || top.URL == nil {
		return
	}
	// The page's address is the browser's; the frame's must be one of
	// the documents the browser knows this tab hosts (it is the new
	// tab's initiator for "Open link in new tab"), else the page's.
	m.PageURL = top.URL.String()
	var docs []broker.Doc // every document at that URL (A > B > A has two)
	t.net.Docs.Find(func(d broker.Doc) bool {
		if d.URL != nil && d.URL.String() == m.FrameURL && len(docs) < broker.MaxDocs {
			docs = append(docs, d)
		}
		return false
	})
	var o Opener
	if len(docs) == 0 {
		m.FrameURL = m.PageURL
		o = t.withContext(top)
	} else {
		cands := make([]Opener, len(docs))
		for i, d := range docs {
			cands[i] = t.withContext(d)
		}
		o = leastAuthority(cands)
	}
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if !t.closed {
		// The opener keeps an opaque (sandboxed) document opaque: the UI
		// must not rebuild one from the URL.
		t.o.OnContextMenu(m, o)
	}
}

// leastAuthority picks, among the documents a menu's frame URL may
// name, the one with the least authority: opaque, then a frame with a
// cross-site ancestor, then any frame, then the top level.
func leastAuthority(cands []Opener) Opener {
	rank := func(o Opener) int {
		switch c := o.FetchContext(); {
		case c.Origin == "null":
			return 3
		case c.CrossSiteAncestor && c.Frame:
			return 2
		case c.Frame:
			return 1
		}
		return 0
	}
	best := cands[0]
	for _, o := range cands[1:] {
		if rank(o) > rank(best) {
			best = o
		}
	}
	return best
}

func (t *Tab) touchSelection(s proto.TouchSelection) {
	t.menu.mu.Lock()
	ok := t.menu.longPress
	if ok {
		t.menu.selActive = s.Active
	}
	t.menu.mu.Unlock()
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if ok && !t.closed && t.o.OnTouchSelection != nil {
		t.o.OnTouchSelection(s)
	}
}

// endMenus: the tab ended. No menu request or long press carries over;
// a touch selection the UI shows ends (the tab may never say so).
func (t *Tab) endMenus() {
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	t.endMenusLocked()
}

// endMenusLocked is endMenus with t.stateMu held: the document changed
// (permCommitted, under OnCommit's lock).
func (t *Tab) endMenusLocked() {
	t.menu.mu.Lock()
	t.menu.used, t.menu.longPress = true, false
	active := t.menu.selActive
	t.menu.selActive = false
	t.menu.mu.Unlock()
	if active && !t.closed && t.o.OnTouchSelection != nil {
		t.o.OnTouchSelection(proto.TouchSelection{})
	}
}

// LongPress sends a long press at x, y (page-area device pixels), in
// order with the other input; the channel (buffered) receives what it
// did (engine.TouchPress values; 0 if the tab did not answer in time or
// ended).
func (t *Tab) LongPress(x, y int, mods platform.Mods) <-chan uint8 {
	ch := make(chan uint8, 1)
	t.menuAsked(true)
	t.menu.mu.Lock()
	t.menu.seq++
	seq := t.menu.seq
	if t.menu.pending == nil {
		t.menu.pending = map[uint64]chan uint8{}
	}
	if len(t.menu.pending) >= maxLongPresses {
		t.menu.mu.Unlock()
		ch <- 0
		return ch
	}
	t.menu.pending[seq] = ch
	t.menu.mu.Unlock()
	if t.mux.Notify(proto.KInput, proto.EncodeLongPress(seq, x, y, mods)) != nil {
		t.longPressDone(seq, 0)
		return ch
	}
	time.AfterFunc(longPressWait, func() { t.longPressDone(seq, 0) })
	return ch
}

// longPressDone answers long press seq once (later answers are ignored).
func (t *Tab) longPressDone(seq uint64, v uint8) {
	t.menu.mu.Lock()
	ch := t.menu.pending[seq]
	delete(t.menu.pending, seq)
	t.menu.mu.Unlock()
	if ch != nil {
		ch <- v
	}
}

// dropLongPresses answers every pending long press: the tab ended.
func (t *Tab) dropLongPresses() {
	t.menu.mu.Lock()
	var seqs []uint64
	for s := range t.menu.pending {
		seqs = append(seqs, s)
	}
	t.menu.mu.Unlock()
	for _, s := range seqs {
		t.longPressDone(s, 0)
	}
}

// ContextCommand sends the user's choice in the context menu id.
func (t *Tab) ContextCommand(id uint64, cmd, arg string) {
	if b := proto.EncodeContextCmd(id, cmd, arg); b != nil {
		t.noteMenuCommand(cmd)
		t.mux.Notify(proto.KInput, b)
	}
}

// noteMenuCommand: Paste allows a clipboard read, Copy and Cut a write,
// as their shortcuts would (clipboard.go).
func (t *Tab) noteMenuCommand(cmd string) {
	switch cmd {
	case "paste":
		t.notePasteCommand()
	case "copy", "cut":
		t.noteCopyCommand()
	}
}

// TouchSelectionMove, TouchSelectionCommand and TouchSelectionClear act
// on the touch selection (as engine.Page's).
func (t *Tab) TouchSelectionMove(handle, x, y int, begin bool) {
	if b := proto.EncodeTSelMove(handle, x, y, begin); b != nil {
		t.mux.Notify(proto.KInput, b)
	}
}

func (t *Tab) TouchSelectionCommand(cmd string) {
	if b := proto.EncodeTSelCmd(cmd); b != nil {
		t.noteMenuCommand(cmd)
		t.mux.Notify(proto.KInput, b)
	}
}

func (t *Tab) TouchSelectionClear(collapse bool) {
	t.mux.Notify(proto.KInput, proto.EncodeTSelClear(collapse))
}

var errNoImage = errors.New("host: no image")

// ContextImage receives the image of the context menu id (Copy image).
func (t *Tab) ContextImage(id uint64) (*image.RGBA, error) {
	if id == 0 {
		return nil, errNoImage
	}
	ctx, cancel := context.WithTimeout(context.Background(), imageWait)
	defer cancel()
	_, body, err := t.mux.CallStream(ctx, proto.KContextImage, proto.EncodeMenuID(id))
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errNoImage
	}
	defer body.Close()
	var hb [8]byte
	if _, err := io.ReadFull(body, hb[:]); err != nil {
		return nil, err
	}
	h, err := proto.DecodeImageHead(hb[:])
	if err != nil {
		return nil, err
	}
	if h.W == 0 {
		return nil, errNoImage
	}
	img := image.NewRGBA(image.Rect(0, 0, h.W, h.H)) // at most MaxImagePixels
	if _, err := io.ReadFull(body, img.Pix); err != nil {
		return nil, err
	}
	return img, nil
}
