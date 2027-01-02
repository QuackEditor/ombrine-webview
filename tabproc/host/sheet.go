package host

import (
	"errors"
	"sync"
	"time"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// Touch form sheets a tab's page asks for (proto.SelectSheet,
// proto.PickerSheet): the browser shows one only for the user's input in
// the tab, one sheet per input, and passes the user's choice back.

type sheetState struct {
	mu   sync.Mutex
	used time.Time // the activation the last sheet was shown for
}

// sheetAllowed reports whether a sheet may follow the latest user input
// (once per input; the input is not used up for anything else).
func (t *Tab) sheetAllowed() bool {
	act := t.lastActivation()
	if act.IsZero() || time.Since(act) > activationWindow {
		return false
	}
	t.sheet.mu.Lock()
	defer t.sheet.mu.Unlock()
	if !act.After(t.sheet.used) {
		return false
	}
	t.sheet.used = act
	return true
}

func (t *Tab) selectSheet(m wire.Msg) {
	s, err := proto.DecodeSelectSheet(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad select sheet"))
		return
	}
	if t.o.OnSelectSheet != nil && t.sheetAllowed() {
		t.o.OnSelectSheet(t, s)
	}
}

func (t *Tab) pickerSheet(m wire.Msg) {
	s, err := proto.DecodePickerSheet(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad picker sheet"))
		return
	}
	if t.o.OnPickerSheet != nil && t.sheetAllowed() {
		t.o.OnPickerSheet(t, s)
	}
}

// SelectSheetDone passes the user's options (nil: dismissed) back.
func (t *Tab) SelectSheetDone(id uint64, picked []int) error {
	return t.mux.Notify(proto.KSheetDone, proto.SheetDone{ID: id, Select: true, Picked: picked}.Encode())
}

// PickerSheetDone passes the picked value ("" clears) back.
func (t *Tab) PickerSheetDone(id uint64, value string) error {
	return t.mux.Notify(proto.KSheetDone, proto.SheetDone{ID: id, Value: value}.Encode())
}
