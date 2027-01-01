//go:build !linux

package host

// ProcessMemory: no OS accounting of tab processes here yet (Windows
// and macOS need process APIs outside syscall); ok is false.
func (t *Tab) ProcessMemory() (bytes int64, ok bool) { return 0, false }
