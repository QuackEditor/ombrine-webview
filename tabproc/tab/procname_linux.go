//go:build linux

package tab

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// argv is the process's original argument area: the kernel shows it as
// /proc/PID/cmdline (ps aux). The Go runtime's os.Args strings point
// into it (they are not copies on Linux), so it is found from them.
var argv struct {
	once sync.Once
	area []byte // nil if the arguments are not one contiguous area
}

// setProcName shows name as the process name: the thread name (comm:
// top, ps -e, pgrep; 15 bytes) and the command line ("ombrine tab:
// name", within the original arguments' length). The thread name is
// set only on the main thread, whose name is the process's. name is
// printable ASCII (proto.DecodeProcName).
func setProcName(name string) {
	if syscall.Gettid() == os.Getpid() {
		// The main thread's name is the process's (another thread's
		// would show only in thread lists).
		comm := make([]byte, 16)
		copy(comm[:15], name)
		syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_NAME, uintptr(unsafe.Pointer(&comm[0])), 0)
	}

	argv.once.Do(func() {
		if len(os.Args) == 0 || len(os.Args[0]) == 0 {
			return
		}
		start := unsafe.StringData(os.Args[0])
		end := uintptr(unsafe.Pointer(start)) + uintptr(len(os.Args[0]))
		for _, a := range os.Args[1:] {
			// Each argument follows the previous one's NUL.
			if len(a) == 0 || uintptr(unsafe.Pointer(unsafe.StringData(a))) != end+1 {
				return
			}
			end += 1 + uintptr(len(a))
		}
		argv.area = unsafe.Slice(start, end-uintptr(unsafe.Pointer(start)))
	})
	if a := argv.area; a != nil {
		// The area ends before the last argument's NUL, which stays:
		// the kernel then shows the area as it is (NULs as spaces).
		n := copy(a, "ombrine tab: "+name)
		clear(a[n:])
	}
}
