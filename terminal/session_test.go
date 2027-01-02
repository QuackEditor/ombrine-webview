//go:build linux || darwin || windows

package terminal

import (
	"strings"
	"testing"
	"time"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func screenContains(emu *Emulator, want string) bool {
	s := emu.Snapshot()
	for y := range s.Cells {
		if strings.Contains(rowText(s, y), want) {
			return true
		}
	}
	return false
}
