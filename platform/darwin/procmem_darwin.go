//go:build darwin && !ios

package darwin

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const procPIDTaskInfo = 4

// procTaskInfo is the prefix of proc_taskinfo through pti_resident_size.
type procTaskInfo struct {
	VirtualSize  uint64
	ResidentSize uint64
	TotalUser    uint64
	TotalSystem  uint64
	ThreadsUser  uint64
	ThreadsSys   uint64
	Policy       int32
	Faults       int32
	Pageins      int32
	CowFaults    int32
	MessagesSent int32
	MessagesRecv int32
	SyscallsMach int32
	SyscallsUnix int32
	Csw          int32
	Threadnum    int32
	Numrunning   int32
	Priority     int32
}

var (
	procMemOnce sync.Once
	procMemErr  error
	procPidinfo func(pid int32, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
)

func loadProcMem() error {
	procMemOnce.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				procMemErr = fmt.Errorf("darwin: binding proc_pidinfo: %v", r)
			}
		}()
		h, err := purego.Dlopen("/usr/lib/libproc.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			// libproc is also exported by libSystem on current macOS.
			h, err = purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		}
		if err != nil {
			procMemErr = fmt.Errorf("darwin: dlopen libproc: %w", err)
			return
		}
		purego.RegisterLibFunc(&procPidinfo, h, "proc_pidinfo")
	})
	return procMemErr
}

// ProcessResidentMemory is pid's resident size from proc_pidinfo.
// ok is false if the process cannot be queried.
func ProcessResidentMemory(pid int) (bytes int64, ok bool) {
	if pid <= 0 || loadProcMem() != nil || procPidinfo == nil {
		return 0, false
	}
	var info procTaskInfo
	n := procPidinfo(int32(pid), procPIDTaskInfo, 0, unsafe.Pointer(&info), int32(unsafe.Sizeof(info)))
	if n < int32(unsafe.Sizeof(info)) || info.ResidentSize > 1<<40 {
		return 0, false
	}
	return int64(info.ResidentSize), true
}
