package mpris

import (
	"os"
	"testing"
	"time"

	"browser/platform/osmedia"
)

// TestRealSessionBus registers a player on the real session bus for
// BROWSER_MPRIS_REAL_SECONDS (default 10) so that a desktop media panel,
// busctl or playerctl can be tried against it; actions are logged. Run
// it under dbus-run-session to keep it off the desktop's bus.
func TestRealSessionBus(t *testing.T) {
	if os.Getenv("BROWSER_DBUS_REAL") != "1" {
		t.Skip("set BROWSER_DBUS_REAL=1 to talk to the session bus")
	}
	d := 10 * time.Second
	if v, err := time.ParseDuration(os.Getenv("BROWSER_MPRIS_REAL_SECONDS") + "s"); err == nil && v > 0 {
		d = v
	}
	pl := New()
	defer pl.Close()
	pl.SetMediaActionHandler(func(a string, seek float64) { t.Logf("action %s %v", a, seek) })
	pl.SetMediaSession(osmedia.Session{Title: "Ombrine test tone", Artist: "A440 Orchestra", State: "playing",
		Actions:  []string{"play", "pause", "seekto", "nexttrack", "previoustrack"},
		Duration: 60, Position: 5, Rate: 1, HasPosition: true})
	t.Logf("registered as %s for %v", pl.name, d)
	time.Sleep(d)
}
