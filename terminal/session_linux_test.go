//go:build linux

package terminal

import (
	"testing"
	"time"
)

// The kernel knows the new size: the child sees it through the
// terminal's settings.
func TestSessionResizeReachesChild(t *testing.T) {
	emu := New(40, 6)
	s, err := Start(emu, Config{
		Shell: "/bin/sh",
		Args:  []string{"-c", "stty size; sleep 1"},
		Env:   []string{"PATH=/bin:/usr/bin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Resize(20, 3); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stty size output", func() bool { return screenContains(emu, "3 20") })
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session did not finish")
	}
}
