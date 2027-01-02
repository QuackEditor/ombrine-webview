package tab

import "browser/internal/gctune"

// startGC installs the browser's garbage collector policy (internal/gctune)
// in the tab process. cmd/browser starts it in the browser process only
// (sandbox.RunIfChild runs a tab before that), so a tab used to run with
// plain GOGC=100 and no soft memory limit: the collector ran every few MB
// on small heaps (measured on 14 game workloads: 26% of the time; 1.26x
// faster with the policy, peak RSS 17 -> 55 MB median), and
// gctune.HeapOver always said false, so the host never saw the tab's
// memory pressure (lifecycle.go).
//
// It runs in prepare, before lockdown, while the machine's memory
// (/proc/meminfo, GlobalMemoryStatusEx, sysctl) and CPU topology are
// still readable. The soft limit is the single-process one (a fraction
// of physical memory): one tab past it is enough for the host to trim it
// and then stop it. The heap-goal floor is per process, so with many tabs
// it is smaller on small machines.
func startGC() {
	gctune.Start(tabGCConfig(gctune.PhysicalMemory()))
}

// tabGCConfig is the tab's policy for a machine with phys bytes of memory
// (0: unknown).
func tabGCConfig(phys int64) gctune.Config {
	c := gctune.Config{
		// The seccomp filter refuses PR_SET_THP_DISABLE (helper
		// prctlAllowed); do not try it at every quiet period.
		KeepTHP: true,
	}
	if phys > 0 {
		// 32 MB (gctune's default) from 4 GB up, less below.
		c.Floor = min(32<<20, max(8<<20, phys/128))
	}
	return c
}
