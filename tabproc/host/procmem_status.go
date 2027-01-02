//go:build linux || android

package host

import (
	"os"
	"strconv"
	"strings"
)

// ProcessMemory is the tab process's resident memory as the kernel
// counts it (/proc/PID/status): anonymous memory plus shared memory, as
// on Windows and macOS. Shared memory includes the frame slots the tab
// shares with the browser (only the resident ones, never the untouched
// reservation) and whatever the tab maps from a memfd of its own. The
// reservation's length is not subtracted: RssShmem counts resident pages
// only, so taking the whole 256 MiB off would hide a tab's own shared
// memory up to that size from the budget. Resident file-backed pages are
// left out: they are mostly the program's own text, the same in every tab.
// ok is false once the process has exited.
//
// The PID is read only while the process is not yet reaped: the kernel
// cannot give its PID to another process before that, so a crashed tab
// never counts someone else's memory. Done is checked again after the
// read (a reap during it discards the value).
func (t *Tab) ProcessMemory() (bytes int64, ok bool) {
	anon, shmem, ok := t.rssStatus()
	return anon + shmem, ok
}

// rssStatus reads the process's resident anonymous and shared memory
// from /proc/PID/status (ProcessMemory's accounting).
func (t *Tab) rssStatus() (anon, shmem int64, ok bool) {
	if t.procGone() {
		return 0, 0, false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(t.proc.Pid) + "/status")
	if err != nil || t.procGone() {
		return 0, 0, false
	}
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
			return 0, 0, false
		}
		if k == "RssAnon" {
			anon, haveAnon = n<<10, true
		} else {
			shmem = n << 10
		}
	}
	if !haveAnon {
		return 0, 0, false
	}
	return anon, shmem, true
}
