package engine

import (
	"browser/dom"
	"browser/internal/geom"
	"browser/js"
	"browser/platform"
	"browser/webapi"
)

// Pointer Lock API (Pointer Lock 2.0): element.requestPointerLock(),
// document.exitPointerLock(), pointerLockElement, pointerlockchange and
// pointerlockerror.
//
// The engine keeps the page side: which element holds the lock, the
// checks (a connected element of the active page, a transient user
// activation, allow-pointer-lock in sandboxed frames) and the routing of
// mouse input to the locked element with movementX/Y. The browser does
// the rest through Config.OnPointerLock: it grabs and hides the pointer,
// sends relative motion in MouseEvent.DX/DY, shows how to leave and
// handles Escape itself, then reports the end of a lock it did not ask
// the page for with SetPointerLockState(false). The page never sees the
// key that ended the lock and cannot keep the pointer.

// installPointerLockAPI replaces webapi's Pointer Lock stubs on w.
func installPointerLockAPI(w *webapi.Window, ds *docState) {
	defer func() { _ = recover() }() // never break window creation
	el, doc := w.Class("Element"), w.Class("Document")
	if el == nil || doc == nil {
		return
	}
	el.Method("requestPointerLock", 0, func(c *webapi.Call) js.Value {
		prom, resolve, reject := w.NewPromise()
		unadjusted := false // PointerLockOptions.unadjustedMovement
		if c.Has(0) {
			if o := c.Obj(0); o != nil {
				if v, err := o.Get(c.RT, "unadjustedMovement"); err == nil {
					unadjusted = c.RT.ToBoolean(v)
				}
			}
		}
		if err := ds.requestPointerLock(c.Node(), unadjusted); err != nil {
			ds.queuePointerLockEvent("pointerlockerror")
			if de, ok := err.(*dom.DOMException); ok {
				reject(w.NewDOMException(de.Name, de.Message))
			} else {
				reject(w.ErrorValue(err))
			}
		} else {
			resolve(js.Undefined)
		}
		return prom.Value()
	})
	doc.Method("exitPointerLock", 0, func(c *webapi.Call) js.Value {
		if c.Doc() == ds.doc && ds.p.plat.plDoc == ds {
			ds.p.unlockPointer(true)
		}
		return js.Undefined
	})
	doc.Getter("pointerLockElement", func(c *webapi.Call) js.Value {
		if n := ds.pointerLockElementIn(c.Doc(), nil); n != nil {
			return w.Wrap(n)
		}
		return js.Null
	})
	if sr := w.Class("ShadowRoot"); sr != nil {
		sr.Getter("pointerLockElement", func(c *webapi.Call) js.Value {
			root := c.Node()
			if root == nil {
				return js.Null
			}
			if n := ds.pointerLockElementIn(root.OwnerDocument, root); n != nil {
				return w.Wrap(n)
			}
			return js.Null
		})
	}
}

// pointerLockElementIn returns the locked element as seen from doc, or
// from the shadow root root when it is not nil: retargeted to the
// outermost shadow host that is in that tree, as DocumentOrShadowRoot
// does; nil if the lock is held elsewhere.
func (ds *docState) pointerLockElementIn(doc *dom.Document, root *dom.Node) *dom.Node {
	st := &ds.p.plat
	n := st.plEl
	if n == nil || st.plDoc != ds || doc != ds.doc {
		return nil
	}
	for i := 0; n != nil && i < 256; i++ {
		r := n.Root()
		if (root == nil && r == &ds.doc.Node) || (root != nil && r == root) {
			return n
		}
		h := r.ShadowHost()
		if h == nil {
			return nil
		}
		n = h // retarget to the shadow host and look again
	}
	return nil
}

// requestPointerLock implements element.requestPointerLock().
// unadjusted is the unadjustedMovement option; the browser's relative
// motion is used as it comes either way, but asking again with the other
// value is a change of lock.
func (ds *docState) requestPointerLock(n *dom.Node, unadjusted bool) error {
	p := ds.p
	st := &p.plat
	switch {
	case n == nil || n.Type != dom.ElementNode || !n.IsConnected() || n.OwnerDocument != ds.doc:
		return webapi.DOMErr("WrongDocumentError", "The element is not in a document")
	case ds.unloaded || ds.top() != p.cur || p.hidden:
		return webapi.DOMErr("WrongDocumentError", "The document is not active")
	case ds.sandbox.on && !ds.sandbox.pointerLock:
		p.console("error", "Blocked pointer lock in a sandboxed frame without 'allow-pointer-lock'.")
		return webapi.DOMErr("SecurityError", "Pointer lock is not allowed in this frame")
	case st.plEl != nil && st.plDoc != ds:
		return webapi.DOMErr("InUseAttributeError", "Another document holds the pointer lock")
	}
	if st.plEl != nil {
		// the document already holds the lock: move it to n
		if st.plEl != n || st.plUnadjusted != unadjusted {
			st.plEl, st.plUnadjusted = n, unadjusted
			ds.queuePointerLockEvent("pointerlockchange")
		}
		return nil
	}
	if !ds.hasTransientActivation() {
		p.console("error", "Failed to execute 'requestPointerLock' on 'Element': a user gesture is required.")
		return webapi.DOMErr("NotAllowedError", "A user gesture is required to lock the pointer")
	}
	if p.cfg.OnPointerLock == nil {
		return webapi.DOMErr("NotSupportedError", "Pointer lock is not supported")
	}
	ds.consumeActivation()
	top := p.cur
	st.plEl, st.plDoc, st.plUnadjusted = n, ds, unadjusted
	st.plRawX, st.plRawY = top.in.mx*p.dpr, top.in.my*p.dpr
	p.cfg.OnPointerLock(true, ds.org.Serialize())
	ds.queuePointerLockEvent("pointerlockchange")
	return nil
}

// unlockPointer ends the lock; notifyUI asks the browser to release the
// pointer too (the page or the engine ended it). False if nothing was
// locked.
func (p *Page) unlockPointer(notifyUI bool) bool {
	st := &p.plat
	ds := st.plDoc
	if st.plEl == nil {
		return false
	}
	st.plEl, st.plDoc = nil, nil
	if notifyUI && p.cfg.OnPointerLock != nil {
		org := "null"
		if ds != nil {
			org = ds.org.Serialize()
		}
		p.cfg.OnPointerLock(false, org)
	}
	if ds != nil && !ds.unloaded {
		ds.queuePointerLockEvent("pointerlockchange")
	}
	return true
}

// SetPointerLockState tells the page that the browser released the
// pointer (Escape, focus loss, a tab switch, a grab that failed). Locking
// is only ever asked for by the page, so true is a no-op.
func (p *Page) SetPointerLockState(on bool) {
	if on {
		return
	}
	p.post("user-interaction", func() { p.unlockPointer(false) })
}

// pointerLockLost ends a lock when the window loses focus.
func (p *Page) pointerLockLost() {
	p.unlockPointer(true)
}

// checkPointerLock ends a lock whose element or document went away
// (removed element, navigation, unloaded frame); run after rendering.
func (p *Page) checkPointerLock() {
	st := &p.plat
	el, d := st.plEl, st.plDoc
	if el == nil {
		return
	}
	if d == nil || d.unloaded || d.top() != p.cur || !el.IsConnected() || el.OwnerDocument != d.doc {
		p.unlockPointer(true)
	}
}

// queuePointerLockEvent fires pointerlockchange or pointerlockerror at the
// document in a task.
func (ds *docState) queuePointerLockEvent(typ string) {
	ds.post("user-interaction", func() {
		if ds.unloaded {
			return
		}
		ds.dispatch(&ds.doc.Node, dom.NewEvent(typ, false, false))
	})
}

// lockedMouse delivers e to the locked element while the pointer is
// locked; false if it is not. Coordinates stay where the pointer was
// locked; movementX/Y come from the browser's relative motion (or, from a
// window without it, the change of position).
func (p *Page) lockedMouse(e platform.MouseEvent) bool {
	st := &p.plat
	el, ds := st.plEl, st.plDoc
	if el == nil {
		return false
	}
	if ds == nil || ds.unloaded || !el.IsConnected() || el.OwnerDocument != ds.doc {
		p.unlockPointer(true)
		return false
	}
	dx, dy := e.DX, e.DY
	if dx == 0 && dy == 0 {
		dx, dy = float64(e.X)-st.plRawX, float64(e.Y)-st.plRawY
	}
	st.plRawX, st.plRawY = float64(e.X), float64(e.Y)
	in := &ds.in
	in.mods, in.buttons = e.Mods, e.Buttons
	in.moveX, in.moveY = 0, 0
	if e.Kind == platform.MouseMove {
		in.moveX, in.moveY = dx/p.dpr, dy/p.dpr
	}
	d := ds.mouseDetail(e.Button, geom.Point{})
	switch e.Kind {
	case platform.MouseMove:
		ds.fireMouse(el, "pointermove", true, true, d, nil)
		ds.fireMouse(el, "mousemove", true, true, d, nil)
	case platform.MouseDown:
		d.Detail = 1
		ds.fireMouse(el, "pointerdown", true, true, d, nil)
		ds.fireMouse(el, "mousedown", true, true, d, nil)
	case platform.MouseUp:
		d.Detail = 1
		ds.fireMouse(el, "pointerup", true, true, d, nil)
		ds.fireMouse(el, "mouseup", true, true, d, nil)
		switch e.Button {
		case platform.ButtonLeft:
			if el.IsConnected() {
				ds.click(el, d)
			}
		case platform.ButtonMiddle, platform.ButtonRight:
			ds.fireMouse(el, "auxclick", true, true, d, nil)
		}
	}
	in.moveX, in.moveY = 0, 0
	return true
}

// lockedWheel delivers a wheel event to the locked element while the
// pointer is locked (wherever the pointer was); unless the page cancels
// it, the element's scroll chain takes the delta. False if not locked.
func (p *Page) lockedWheel(e platform.WheelEvent) bool {
	st := &p.plat
	el, ds := st.plEl, st.plDoc
	if el == nil || ds == nil || ds.unloaded || !el.IsConnected() || el.OwnerDocument != ds.doc {
		return false
	}
	ds.in.mods = e.Mods
	d := ds.mouseDetail(0, geom.Point{})
	d.DeltaX, d.DeltaY, d.DeltaMode = e.DX, e.DY, e.DeltaMode
	if !ds.dispatch(el, mouseEvent("wheel", true, true, d, "WheelEvent")) || ds.unloaded || !el.IsConnected() {
		return true
	}
	dx, dy := ds.wheelDelta(e)
	ds.scrollByOpts(el, dx, dy, ds.wheelSource(e))
	return true
}
