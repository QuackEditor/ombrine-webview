//go:build !windows && !darwin && !(js && wasm)

package platform

import (
	"browser/platform/mpris"
	"browser/platform/osmedia"
	"browser/platform/wayland"
	"browser/platform/x11"
)

// MediaControls returns the OS media controls for win, or nil: the
// window itself where it has them (Android), an MPRIS player on the
// D-Bus session bus for X11 and Wayland windows (nothing connects
// before the first session). Close the result when the window closes
// if it is an io.Closer.
func MediaControls(win Window) osmedia.Controls {
	if c, ok := win.(osmedia.Controls); ok {
		return c
	}
	switch win.(type) {
	case *x11.Window, *wayland.Window:
		return mpris.New()
	}
	return nil
}
