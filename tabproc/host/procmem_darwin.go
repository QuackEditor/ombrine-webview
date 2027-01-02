//go:build darwin && !ios

package host

import "browser/platform/darwin"

// ProcessMemory is the tab process's resident size from the OS. It
// includes resident shared pages, including any resident frame slots.
// ok is false once the process has exited. The PID is queried only while
// the process is not yet reaped, and Done is checked again after the query.
func (t *Tab) ProcessMemory() (bytes int64, ok bool) {
	if t.procGone() || t.proc.Pid <= 0 {
		return 0, false
	}
	n, ok := darwin.ProcessResidentMemory(t.proc.Pid)
	if !ok || t.procGone() {
		return 0, false
	}
	return n, true
}
