//go:build windows || darwin || (js && wasm)

package platform

import "browser/platform/osmedia"

// MediaControls returns the OS media controls for win, or nil (see
// osmedia_unix.go).
func MediaControls(win Window) osmedia.Controls {
	if c, ok := win.(osmedia.Controls); ok {
		return c
	}
	return nil
}
