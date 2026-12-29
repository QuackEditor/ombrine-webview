//go:build darwin && !ios && !nogpu

package host

import (
	"strings"
	"syscall"
	"testing"
)

// killExternally ends the process as the system would under memory
// pressure (jetsam sends SIGKILL).
func killExternally(t *testing.T, pid int) {
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

func externalKillExit(e Exit) bool { return e.Code == -1 && strings.Contains(e.Status, "killed") }
