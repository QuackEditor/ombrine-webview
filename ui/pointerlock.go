package ui

import (
	"image"
	"math"
	"time"

	"browser/internal/geom"
	"browser/internal/i18n"
	"browser/platform"
)

// Pointer Lock, browser side: a page's element.requestPointerLock()
// reaches pagePointerLock through engine.Config.OnPointerLock. The lock
// is granted only to the current tab of a window that can lock the
// pointer (platform.PointerLocker); then the pointer is hidden and
// grabbed, all mouse and wheel input goes to that page, and a bubble
// names the site and says how to get the cursor back. Escape always
// ends the lock and never reaches the page; so do focus loss, the window
// system ending it (PointerUnlockEvent), a tab switch, closing the tab
// and a swap of the tab's page (a remote tab handing over to an
// in-process internal page, or back).

type pointerLockState struct {
	t    *tab // tab holding the lock (nil: none)
	page Page // its page when locked: a swapped page ends the lock

	escUp     bool // swallow the Escape that ended a lock until its release
	unfocused bool // the window does not have the focus (FocusEvent)

	noticeUntil time.Time
	noticeText  string
}

// queuedGrants is a page whose lock or fullscreen grant, queued for the
// UI, may have been withdrawn by the time it runs (a tab process: the
// browser ended it on Escape meanwhile, or the process changed).
type queuedGrants interface {
	PointerLockWanted(origin string) bool
	FullscreenWanted(origin string) bool
	// WithdrawPendingGrants: the user pressed Escape: a grant the UI
	// has not acted on yet (or that the page has not asked for yet,
	// with the input before) ends too; fullscreen only when full (not
	// when the window stays fullscreen).
	WithdrawPendingGrants(full bool)
}

// pointerLockHook is the tab's engine.Config.OnPointerLock. Its calls
// are never dropped (postUser): a lost unlock would leave the window
// grabbed, a lost lock the page locked. A lock needs a user gesture and
// an unlock follows a lock, so a page cannot flood the queue.
func (b *Browser) pointerLockHook(t *tab) func(on bool, origin string) {
	return func(on bool, origin string) {
		t.postUser(func(b *Browser) { b.pagePointerLock(t, on, origin) })
	}
}

// pagePointerLock handles a lock asked for (on) or ended (!on) by tab t's
// page; origin is the origin of the locking document.
func (b *Browser) pagePointerLock(t *tab, on bool, origin string) {
	pl := &b.pl
	if !on {
		if pl.t == t {
			b.releasePointerLock(false)
		}
		return
	}
	if q, ok := t.page.(queuedGrants); ok && !q.PointerLockWanted(origin) {
		return // withdrawn before it got here (Escape ran first)
	}
	lk, ok := b.win.(platform.PointerLocker)
	// (a request can come late, from a timer within the activation's
	// lifetime: never while another application has the focus)
	if b.cur() != t || t.page == nil || !ok || b.winHidden || pl.unfocused || t.dialog != nil || t.print != nil || pl.t != nil && pl.t != t {
		t.page.SetPointerLockState(false)
		return
	}
	if pl.t == t && pl.page == t.page {
		return // the page moved its lock to another element
	}
	if err := lk.LockPointer(true); err != nil {
		t.page.SetPointerLockState(false)
		return
	}
	pl.t, pl.page = t, t.page
	b.closeMenus()
	b.startPointerLockNotice(noticeHost(origin))
}

// releasePointerLock ends the lock: the window frees the pointer, and the
// page is told when the browser decided it (notifyPage).
func (b *Browser) releasePointerLock(notifyPage bool) {
	pl := &b.pl
	if pl.t == nil {
		return
	}
	page := pl.page
	pl.t, pl.page = nil, nil
	if lk, ok := b.win.(platform.PointerLocker); ok {
		_ = lk.LockPointer(false)
	}
	if notifyPage && page != nil {
		page.SetPointerLockState(false)
	}
	if !pl.noticeUntil.IsZero() {
		pl.noticeUntil = time.Time{}
		b.dirtyPg = true
	}
}

// checkPointerLock ends a lock whose tab is no longer current, was closed,
// got another page or shows a dialog or print preview that the hidden
// pointer could not reach (after every event).
func (b *Browser) checkPointerLock() {
	pl := &b.pl
	if pl.t == nil {
		return
	}
	if b.cur() != pl.t || pl.t.page != pl.page || b.winHidden || pl.t.dialog != nil || pl.t.print != nil {
		b.releasePointerLock(true)
	}
}

// pointerLockEvent takes the window's input while the pointer is locked;
// true if it handled ev.
func (b *Browser) pointerLockEvent(ev platform.Event) bool {
	pl := &b.pl
	if f, ok := ev.(platform.FocusEvent); ok {
		pl.unfocused = !f.Focused
	}
	if k, ok := ev.(platform.KeyEvent); ok && k.Key == "Escape" && k.Down && !k.Repeat {
		// A grant queued for the UI but not applied yet ends with this
		// Escape too (it may run right after). Fullscreen stays when the
		// window is fullscreen and this Escape only releases a lock (the
		// next one leaves fullscreen).
		if t := b.cur(); t != nil {
			if q, ok := t.page.(queuedGrants); ok {
				q.WithdrawPendingGrants(!(b.fullscreen && pl.t != nil))
			}
		}
	}
	if pl.escUp {
		if k, ok := ev.(platform.KeyEvent); ok && k.Key == "Escape" {
			pl.escUp = k.Down // auto-repeats too, until the release
			return true
		}
	}
	if pl.t == nil {
		return false
	}
	if b.cur() != pl.t || pl.t.page != pl.page {
		b.releasePointerLock(true)
		return false
	}
	switch e := ev.(type) {
	case platform.KeyEvent:
		if e.Key == "Escape" {
			if e.Down {
				b.releasePointerLock(true)
				pl.escUp = true
			}
			return true
		}
	case platform.FocusEvent:
		if !e.Focused {
			b.releasePointerLock(true)
		}
	case platform.PointerUnlockEvent: // the compositor ended the lock
		b.releasePointerLock(true)
		return true
	case platform.MouseEvent:
		e.X -= b.pageX()
		e.Y -= b.ch
		pl.page.SendInput(e)
		return true
	case platform.WheelEvent:
		e.X -= b.pageX()
		e.Y -= b.ch
		pl.page.SendInput(e)
		return true
	}
	return false
}

// The notice: shown each time a page locks the pointer, for
// pointerLockNoticeDuration, so that a page cannot hide the cursor
// without the user knowing how to get it back.
var pointerLockNoticeDuration = 3500 * time.Millisecond

func (b *Browser) startPointerLockNotice(host string) {
	pl := &b.pl
	text := i18n.T("pointerlock.notice", "Press Esc to show your cursor")
	if host != "" {
		if p := b.painter(nil); p != nil {
			suffix := i18n.T("pointerlock.notice_site", "{site} has hidden your cursor. Press Esc to show your cursor", "site", "")
			host = elideHostLeft(p, host, math.Max(b.uiW()-56-p.measure(suffix), 60))
		}
		text = i18n.T("pointerlock.notice_site", "{site} has hidden your cursor. Press Esc to show your cursor", "site", host)
	}
	pl.noticeText = text
	pl.noticeUntil = time.Now().Add(pointerLockNoticeDuration)
	b.dirtyPg = true
	time.AfterFunc(pointerLockNoticeDuration+20*time.Millisecond, func() { b.post(b.tickPointerLockNotice) })
}

// pointerLockNoticeShown reports whether the notice is on screen.
func (b *Browser) pointerLockNoticeShown() bool {
	pl := &b.pl
	return pl.t != nil && !pl.noticeUntil.IsZero() && time.Now().Before(pl.noticeUntil)
}

// tickPointerLockNotice removes an expired notice (repaints the page).
func (b *Browser) tickPointerLockNotice() {
	pl := &b.pl
	if !pl.noticeUntil.IsZero() && !time.Now().Before(pl.noticeUntil) {
		pl.noticeUntil = time.Time{}
		b.dirtyPg = true
	}
}

// paintPointerLockNotice draws the notice over the page, below a
// fullscreen notice, and returns the window rectangle to present.
func (b *Browser) paintPointerLockNotice() image.Rectangle {
	if !b.pointerLockNoticeShown() || b.buf == nil {
		return image.Rectangle{}
	}
	p := b.painter(b.buf)
	pl := &b.pl
	w := math.Min(p.measure(pl.noticeText)+40, b.uiW()-16)
	y := float64(b.ch)/b.scale + 24
	if b.fullscreenNoticeShown() {
		y = b.fullscreenNoticeRect(p).Max.Y + 8
	}
	r := geom.RectXYWH((b.uiW()-w)/2, y, w, 40)
	p.round(r, 8, colToast)
	p.text(pl.noticeText, r.Min.X+20, p.baseline(r.Min.Y, r.H()), r.W()-40, colToastText)
	dr := image.Rect(int(r.Min.X*b.scale)-1, int(r.Min.Y*b.scale)-1, int(math.Ceil(r.Max.X*b.scale))+1, int(math.Ceil(r.Max.Y*b.scale))+1)
	return dr.Intersect(b.buf.Rect)
}
