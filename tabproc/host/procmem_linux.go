package host

import (
	"os"
	"strconv"
	"strings"
)

// ProcessMemory is the tab process's private resident memory as the
// kernel counts it (/proc/PID/statm: resident minus shared pages, so the
// frame slots shared with the browser are left out). Unlike the tab's
// own weight report, the tab cannot understate it. ok is false once the
// process is gone.
func (t *Tab) ProcessMemory() (bytes int64, ok bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(t.proc.Pid) + "/statm")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, false
	}
	res, err1 := strconv.ParseInt(f[1], 10, 64)
	shared, err2 := strconv.ParseInt(f[2], 10, 64)
	if err1 != nil || err2 != nil || res < shared {
		return 0, false
	}
	return (res - shared) * int64(os.Getpagesize()), true
}
