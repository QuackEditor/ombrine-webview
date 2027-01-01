//go:build linux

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

func TestSessionPTYInputOutputResize(t *testing.T) {
	emu := New(40, 6)
	var updates int
	s, err := Start(emu, Config{
		Shell:    "/bin/sh",
		Args:     []string{"-c", "printf 'hello\\n'; read x; echo got:$x; sleep 0.1"},
		Env:      []string{"TERM=xterm-256color", "PATH=/bin:/usr/bin"},
		OnOutput: func() { updates++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waitFor(t, "hello", func() bool { return screenContains(emu, "hello") })
	if _, err := s.Write([]byte("world\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "got:world", func() bool { return screenContains(emu, "got:world") })
	if err := s.Resize(20, 3); err != nil {
		t.Fatal(err)
	}
	if c, r := emu.Size(); c != 20 || r != 3 {
		t.Errorf("size = %dx%d, want 20x3", c, r)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session did not finish")
	}
	waitFor(t, "process exited", func() bool { return screenContains(emu, "process exited") })
	if updates == 0 {
		t.Error("OnOutput never called")
	}
}

func TestSessionCloseKillsChild(t *testing.T) {
	emu := New(40, 6)
	s, err := Start(emu, Config{
		Shell: "/bin/sh",
		Args:  []string{"-c", "sleep 30"},
		Env:   []string{"PATH=/bin:/usr/bin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Close took %v", d)
	}
}
