package ui

import (
	"sync"
	"time"

	"browser/internal/gctune"
	"browser/platform/sandbox"
	"browser/tabproc/host"
)

// The spare tab process (tabproc/host/spare.go): one strict tab process
// started ahead so a new tab does not wait 0.3 to 0.7 s for it. Kept
// while tabs run in processes, at the session's level; none on small
// machines, and none for a while after memory pressure.

// spareMinMemory is the physical memory below which no spare is kept (an
// idle tab process costs tens of MB).
const spareMinMemory = 4 << 30

// spareHold is how long after memory pressure no spare is started.
const spareHold = 5 * time.Minute

var tabSpare struct {
	mu        sync.Mutex
	holdUntil time.Time
}

// keepTabSpare keeps a spare at level (after a tab started in a process).
func keepTabSpare(level sandbox.Level) {
	if level == sandbox.None || gctune.PhysicalMemory() > 0 && gctune.PhysicalMemory() < spareMinMemory {
		host.DisableSpare()
		return
	}
	// Under the lock with the hold: a window's memory pressure cannot
	// slip between the check and the enable.
	tabSpare.mu.Lock()
	defer tabSpare.mu.Unlock()
	if time.Now().Before(tabSpare.holdUntil) {
		return
	}
	host.EnableSpare(level, true) // ExactLevel, as remotepage.go
}

// dropTabSpare drops the spare: tabs go to the browser process, or the
// sandbox level changed (the next tab started keeps one again).
func dropTabSpare() { host.DisableSpare() }

// holdTabSpare drops the spare and keeps none for spareHold (memory
// pressure).
func holdTabSpare() {
	tabSpare.mu.Lock()
	defer tabSpare.mu.Unlock()
	tabSpare.holdUntil = time.Now().Add(spareHold)
	host.DisableSpare()
}
