package ui

// The input method for a page in a tab process: the tab reports the
// focused editable and its caret (IME candidate windows, soft keyboards);
// compositions and soft keyboard edits go to it as input events.

import (
	"image"
	"sync"
	"sync/atomic"

	"browser/engine"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

func (p *remotePage) textInputState(r host.TextInputReport) {
	if f := p.cfg.OnTextInputState; f != nil {
		f(engine.TextInputReport{Focused: r.Focused, HasText: r.HasText, FocusSeq: r.FocusSeq, Gesture: r.Gesture, State: r.State})
	}
}

func (p *remotePage) caretRect(r image.Rectangle, ok bool) {
	if f := p.cfg.OnCaretRect; f != nil {
		f(r, ok)
	}
}

// RevealFocusedEditable scrolls the focused editable into view.
func (p *remotePage) RevealFocusedEditable() {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.RevealFocusedEditable()
	}
}

// Touch form sheets (touchsheet.go) for a page in a tab process. The
// sheet the browser shows carries a handle of its own, bound to the tab
// process that asked and the tab's sheet ID: an answer reaches that
// process only (a crashed one's successor numbers its sheets afresh).

type remoteSheet struct {
	mu     sync.Mutex
	handle uint64    // the browser's ID of the sheet shown (0: none)
	tab    *host.Tab // the process that asked
	id     uint64    // its sheet ID
}

var remoteSheetSeq atomic.Uint64

// sheetHandle records a sheet the process t asked for and returns the
// browser's handle for it.
func (p *remotePage) sheetHandle(t *host.Tab, id uint64) uint64 {
	h := remoteSheetSeq.Add(1)
	p.sheet.mu.Lock()
	p.sheet.handle, p.sheet.tab, p.sheet.id = h, t, id
	p.sheet.mu.Unlock()
	return h
}

// sheetTarget returns the process and its sheet ID for an answer to
// handle h, if that process still runs the page; the handle is spent.
func (p *remotePage) sheetTarget(h uint64) (*host.Tab, uint64, bool) {
	p.sheet.mu.Lock()
	t, id, ok := p.sheet.tab, p.sheet.id, h != 0 && h == p.sheet.handle
	if ok {
		p.sheet.handle, p.sheet.tab = 0, nil
	}
	p.sheet.mu.Unlock()
	if !ok || t == nil || t != p.current() || p.isCrashed() {
		return nil, 0, false
	}
	return t, id, true
}

func (p *remotePage) selectSheet(t *host.Tab, s proto.SelectSheet) {
	f := p.cfg.OnSelectSheet
	if f == nil {
		return
	}
	es := engine.SelectSheet{ID: p.sheetHandle(t, s.ID), Multiple: s.Multiple, Rows: make([]engine.SelectSheetRow, len(s.Rows))}
	for i, r := range s.Rows {
		es.Rows[i] = engine.SelectSheetRow{Label: r.Label, Option: r.Option, Indent: r.Indent, Disabled: r.Disabled, Selected: r.Selected}
	}
	f(es)
}

func (p *remotePage) pickerSheet(t *host.Tab, s proto.PickerSheet) {
	if f := p.cfg.OnPickerSheet; f != nil {
		f(engine.PickerSheet{ID: p.sheetHandle(t, s.ID), Kind: s.Kind, Value: s.Value, Min: s.Min, Max: s.Max, Step: s.Step})
	}
}

func (p *remotePage) SelectSheetDone(h uint64, picked []int) {
	if t, id, ok := p.sheetTarget(h); ok {
		t.SelectSheetDone(id, picked)
	}
}

func (p *remotePage) PickerSheetDone(h uint64, value string) {
	if t, id, ok := p.sheetTarget(h); ok {
		t.PickerSheetDone(id, value)
	}
}

// selectSheetFn and pickerSheetFn: the sheet callbacks for the tab
// process when this window shows sheets (touch); else nil, and the page
// opens its own <select> popup.
func (p *remotePage) selectSheetFn() func(*host.Tab, proto.SelectSheet) {
	if p.cfg.OnSelectSheet == nil {
		return nil
	}
	return p.selectSheet
}

func (p *remotePage) pickerSheetFn() func(*host.Tab, proto.PickerSheet) {
	if p.cfg.OnPickerSheet == nil {
		return nil
	}
	return p.pickerSheet
}
