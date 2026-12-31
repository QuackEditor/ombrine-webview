package host

import "browser/tabproc/proto"

// SetDisplay sends the browser's changed display and accessibility
// preferences to the tab.
func (t *Tab) SetDisplay(d proto.Display) error {
	b := d.Encode()
	if b == nil {
		return nil
	}
	return t.mux.Notify(proto.KDisplay, b)
}
