package host

import (
	"os"
	"strconv"
	"strings"
)

// ProcessMemory is the tab process's resident memory as the kernel
// counts it (/proc/PID/status): anonymous memory plus shared memory past
// the frame slots it shares with the browser, so memory the tab maps
// from a memfd of its own counts too. ok is false once the process has
// exited.
//
// The PID is read only while the process is not yet reaped: the kernel
// cannot give its PID to another process before that, so a crashed tab
// never counts someone else's memory. Done is checked again after the
// read (a reap during it discards the value).
func (t *Tab) ProcessMemory() (bytes int64, ok bool) {
	if t.procGone() {
		return 0, false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(t.proc.Pid) + "/status")
	if err != nil || t.procGone() {
		return 0, false
	}
	var anon, shmem int64
	var haveAnon bool
	for _, line := range strings.Split(string(b), "\n") {
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		switch k {
		case "RssAnon", "RssShmem":
		default:
			continue
		}
		f := strings.Fields(v)
		if len(f) < 1 {
			continue
		}
		n, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil || n < 0 || n > 1<<40 {
			return 0, false
		}
		if k == "RssAnon" {
			anon, haveAnon = n<<10, true
		} else {
			shmem = n << 10
		}
	}
	if !haveAnon {
		return 0, false
	}
	return anon + max(0, shmem-int64(len(t.proc.Shm))), true
}

func (t *Tab) procGone() bool {
	select {
	case <-t.proc.Done():
		return true
	default:
		return false
	}
}
