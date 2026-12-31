//go:build !linux

package sandbox

// No tab GPU backend is implemented on these platforms.
func AvailableHardwareCaps(caps Cap) Cap { return caps &^ GPU }
func childHardwareCaps(caps Cap) Cap     { return caps }
