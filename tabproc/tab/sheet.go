package tab

import (
	"browser/engine"
	"browser/tabproc/proto"
)

// Touch form sheets: shown by the browser (proto.SelectSheet,
// proto.PickerSheet), answered with KSheetDone.

func (t *tab) selectSheet(s engine.SelectSheet) {
	m := proto.SelectSheet{ID: s.ID, Multiple: s.Multiple, Rows: make([]proto.SheetRow, len(s.Rows))}
	for i, r := range s.Rows {
		m.Rows[i] = proto.SheetRow{Label: r.Label, Option: r.Option, Indent: r.Indent, Disabled: r.Disabled, Selected: r.Selected}
	}
	t.mux.Notify(proto.KSelectSheet, m.Encode())
}

func (t *tab) pickerSheet(s engine.PickerSheet) {
	t.mux.Notify(proto.KPickerSheet, proto.PickerSheet{ID: s.ID, Kind: s.Kind, Value: s.Value, Min: s.Min, Max: s.Max, Step: s.Step}.Encode())
}

func (t *tab) sheetDone(p *engine.Page, b []byte) {
	d, err := proto.DecodeSheetDone(b)
	if err != nil || p == nil {
		return
	}
	if d.Select {
		p.SelectSheetDone(d.ID, d.Picked)
	} else {
		p.PickerSheetDone(d.ID, d.Value)
	}
}

// selectSheetFn and pickerSheetFn: the engine's callbacks when the
// browser shows sheets (else nil: the page's own popup).
func (t *tab) selectSheetFn(on bool) func(engine.SelectSheet) {
	if !on {
		return nil
	}
	return t.selectSheet
}

func (t *tab) pickerSheetFn(on bool) func(engine.PickerSheet) {
	if !on {
		return nil
	}
	return t.pickerSheet
}
