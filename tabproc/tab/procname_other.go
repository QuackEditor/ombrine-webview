//go:build !linux

package tab

// setProcName: process names are shown only on Linux (Windows and macOS
// show the executable's name, which cannot change).
func setProcName(name string) {}
