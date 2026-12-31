package ui

// The input method for a page in a tab process: the tab reports the
// focused editable and its caret (IME candidate windows, soft keyboards);
// compositions and soft keyboard edits go to it as input events.

import (
	"image"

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

// Touch form sheets (touchsheet.go) for a page in a tab process.

func (p *remotePage) selectSheet(s proto.SelectSheet) {
	f := p.cfg.OnSelectSheet
	if f == nil {
		return
	}
	es := engine.SelectSheet{ID: s.ID, Multiple: s.Multiple, Rows: make([]engine.SelectSheetRow, len(s.Rows))}
	for i, r := range s.Rows {
		es.Rows[i] = engine.SelectSheetRow{Label: r.Label, Option: r.Option, Indent: r.Indent, Disabled: r.Disabled, Selected: r.Selected}
	}
	f(es)
}

func (p *remotePage) pickerSheet(s proto.PickerSheet) {
	if f := p.cfg.OnPickerSheet; f != nil {
		f(engine.PickerSheet{ID: s.ID, Kind: s.Kind, Value: s.Value, Min: s.Min, Max: s.Max, Step: s.Step})
	}
}

func (p *remotePage) SelectSheetDone(id uint64, picked []int) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.SelectSheetDone(id, picked)
	}
}

func (p *remotePage) PickerSheetDone(id uint64, value string) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.PickerSheetDone(id, value)
	}
}
