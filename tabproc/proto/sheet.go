package proto

import (
	"strings"

	"browser/tabproc/wire"
)

// Touch form sheets: a tab's page asks the browser for its <select>
// list or its date, time or color picker (engine.SelectSheet,
// engine.PickerSheet: KSelectSheet, KPickerSheet), and the browser
// answers with the user's choice (KSheetDone).

// SheetRow is one row of a select sheet: an option or (Option -1) a
// group heading.
type SheetRow struct {
	Label                      string
	Option                     int
	Indent, Disabled, Selected bool
}

type SelectSheet struct {
	ID       uint64
	Multiple bool
	Rows     []SheetRow
}

type PickerSheet struct {
	ID                          uint64
	Kind, Value, Min, Max, Step string
}

// SheetDone answers a sheet: Picked (option indices) for a select sheet,
// Value for a picker. A nil Picked: the select sheet was dismissed.
type SheetDone struct {
	ID     uint64
	Select bool
	Picked []int
	Value  string
}

// Sheet limits (the engine's maxSheetRows, maxSheetLabel,
// maxPickerAttrLen); a select sheet's rows past the message's size are
// left out.
const (
	MaxSheetRows  = 5000
	maxSheetLabel = 200
	maxPickerAttr = 64
	maxSheetBytes = 100 << 10
)

func (m SelectSheet) Encode() []byte {
	var w wire.Writer
	w.U64(m.ID)
	w.Bool(m.Multiple)
	n, size := 0, 0
	for _, r := range m.Rows {
		size += len(clip(r.Label, maxSheetLabel)) + 11
		if n == MaxSheetRows || size > maxSheetBytes {
			break
		}
		n++
	}
	w.U32(uint32(n))
	for _, r := range m.Rows[:n] {
		w.Str(clip(r.Label, maxSheetLabel))
		w.U32(uint32(int32(max(r.Option, -1))))
		w.Bool(r.Indent)
		w.Bool(r.Disabled)
		w.Bool(r.Selected)
	}
	return w.Out()
}

func DecodeSelectSheet(b []byte) (SelectSheet, error) {
	r := wire.NewReader(b)
	m := SelectSheet{ID: r.U64(), Multiple: r.Bool()}
	n := int(r.U32())
	if n < 0 || n > MaxSheetRows || n*7 > len(b) {
		return SelectSheet{}, ErrBad
	}
	m.Rows = make([]SheetRow, 0, n)
	for range n {
		row := SheetRow{Label: strings.ToValidUTF8(r.Str(maxSheetLabel), "\uFFFD"), Option: int(int32(r.U32())), Indent: r.Bool(), Disabled: r.Bool(), Selected: r.Bool()}
		if row.Option < -1 || row.Option >= MaxSheetRows {
			return SelectSheet{}, ErrBad
		}
		m.Rows = append(m.Rows, row)
	}
	if r.Done() != nil || m.ID == 0 {
		return SelectSheet{}, ErrBad
	}
	return m, nil
}

var pickerKinds = []string{"date", "time", "datetime-local", "month", "week", "color"}

func (m PickerSheet) Encode() []byte {
	var w wire.Writer
	w.U64(m.ID)
	for _, s := range []string{m.Kind, m.Value, m.Min, m.Max, m.Step} {
		w.Str(clip(s, maxPickerAttr))
	}
	return w.Out()
}

func DecodePickerSheet(b []byte) (PickerSheet, error) {
	r := wire.NewReader(b)
	m := PickerSheet{ID: r.U64()}
	vs := [5]string{}
	for i := range vs {
		vs[i] = strings.ToValidUTF8(r.Str(maxPickerAttr), "")
	}
	m.Kind, m.Value, m.Min, m.Max, m.Step = vs[0], vs[1], vs[2], vs[3], vs[4]
	ok := false
	for _, k := range pickerKinds {
		ok = ok || m.Kind == k
	}
	if r.Done() != nil || m.ID == 0 || !ok {
		return PickerSheet{}, ErrBad
	}
	return m, nil
}

func (m SheetDone) Encode() []byte {
	var w wire.Writer
	w.U64(m.ID)
	w.Bool(m.Select)
	w.Bool(m.Picked == nil)
	n := min(len(m.Picked), MaxSheetRows)
	w.U32(uint32(n))
	for _, i := range m.Picked[:n] {
		w.U32(uint32(min(max(i, 0), MaxSheetRows)))
	}
	w.Str(clip(m.Value, maxPickerAttr))
	return w.Out()
}

func DecodeSheetDone(b []byte) (SheetDone, error) {
	r := wire.NewReader(b)
	m := SheetDone{ID: r.U64(), Select: r.Bool()}
	dismissed := r.Bool()
	n := int(r.U32())
	if n < 0 || n > MaxSheetRows {
		return SheetDone{}, ErrBad
	}
	m.Picked = make([]int, n)
	for i := range m.Picked {
		m.Picked[i] = int(r.U32())
		if m.Picked[i] < 0 || m.Picked[i] > MaxSheetRows {
			return SheetDone{}, ErrBad
		}
	}
	m.Value = r.Str(maxPickerAttr)
	if r.Done() != nil || dismissed && n != 0 {
		return SheetDone{}, ErrBad
	}
	if dismissed {
		m.Picked = nil
	}
	return m, nil
}
