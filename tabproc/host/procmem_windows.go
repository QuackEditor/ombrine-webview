//go:build windows

package host

import (
	"syscall"
	"unsafe"
)

const processQueryLimited = 0x1000

var (
	modkernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess             = modkernel32.NewProc("OpenProcess")
	procCloseHandle             = modkernel32.NewProc("CloseHandle")
	procK32GetProcessMemoryInfo = modkernel32.NewProc("K32GetProcessMemoryInfo")
)

// processMemoryCountersEx matches PROCESS_MEMORY_COUNTERS_EX.
type processMemoryCountersEx struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

// ProcessMemory is the tab process's working set. It includes resident
// shared pages, including any resident frame slots.
// ok is false once the process has exited.
// The PID is queried only while the process is not yet reaped, and Done
// is checked again after the query.
func (t *Tab) ProcessMemory() (bytes int64, ok bool) {
	if t.procGone() || t.proc.Pid <= 0 {
		return 0, false
	}
	h, _, _ := procOpenProcess.Call(processQueryLimited, 0, uintptr(uint32(t.proc.Pid)))
	if h == 0 {
		return 0, false
	}
	defer procCloseHandle.Call(h)
	var c processMemoryCountersEx
	c.cb = uint32(unsafe.Sizeof(c))
	r, _, _ := procK32GetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&c)), uintptr(c.cb))
	if r == 0 || t.procGone() {
		return 0, false
	}
	n := int64(c.workingSetSize)
	if n < 0 || n > 1<<40 {
		return 0, false
	}
	return n, true
}
