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
)

type menuState struct {
	mu        sync.Mutex
	asked     time.Time // last right click, menu key or long press sent
	used      bool      // a menu opened since
	longPress bool      // a long press was sent (touch selections follow one)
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
		ask = e.Down && !e.Repeat && (e.Key == "ContextMenu" || e.Key == "F10")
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

// contextMenu checks the tab's report and passes it to the UI.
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
	if _, found := t.net.Docs.Find(func(d broker.Doc) bool { return d.URL != nil && d.URL.String() == m.FrameURL }); !found {
		m.FrameURL = m.PageURL
	}
	t.o.OnContextMenu(m)
}

func (t *Tab) touchSelection(s proto.TouchSelection) {
	t.menu.mu.Lock()
	ok := t.menu.longPress
	t.menu.mu.Unlock()
	if ok && t.o.OnTouchSelection != nil {
		t.o.OnTouchSelection(s)
	}
}

// LongPress sends a long press at x, y (page-area device pixels); the
// channel (buffered) receives what it did (engine.TouchPress values;
// 0 if the tab did not answer in time).
func (t *Tab) LongPress(x, y int, mods platform.Mods) <-chan uint8 {
	ch := make(chan uint8, 1)
	t.menuAsked(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), longPressWait)
		defer cancel()
		v, err := t.mux.Call(ctx, proto.KLongPress, proto.EncodeLongPress(x, y, mods))
		if err != nil || len(v.Payload) != 1 || v.Payload[0] > proto.MaxTouchPress {
			ch <- 0
			return
		}
		ch <- v.Payload[0]
	}()
	return ch
}

// ContextCommand sends the user's choice in the context menu id.
func (t *Tab) ContextCommand(id uint64, cmd, arg string) {
	if b := proto.EncodeContextCmd(id, cmd, arg); b != nil {
		if cmd == "paste" {
			t.notePasteCommand() // clipboard.go
		}
		t.mux.Notify(proto.KInput, b)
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
		if cmd == "paste" {
			t.notePasteCommand()
		}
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
