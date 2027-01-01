//go:build !linux && !android && !windows && (!darwin || ios)

package host

// ProcessMemory: no OS accounting of tab processes on this system.
func (t *Tab) ProcessMemory() (bytes int64, ok bool) { return 0, false }
