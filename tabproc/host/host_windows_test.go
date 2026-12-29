//go:build windows && !nogpu

package host

import (
	"os"
	"testing"
)

// killExternally ends the process from outside, as TerminateProcess
// (os.Process.Kill exits it with code 1).
func killExternally(t *testing.T, pid int) {
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Release()
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
}

func externalKillExit(e Exit) bool { return e.Code == 1 }
