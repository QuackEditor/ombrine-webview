//go:build windows && !nogpu

package sandbox

import (
	"strings"
	"testing"
)

// GPU-only tabs have no backend on Windows and keep the strict locks.
func TestLaunchGPULockSteps(t *testing.T) {
	plain := launch(t, ReadFonts)
	if d := plain.Strength().Detail; !strings.Contains(d, "win32k") || !strings.Contains(d, "nodyncode") {
		t.Fatalf("strict process without win32k/dynamic-code lock-down: %s", d)
	}
	gpu := launch(t, ReadFonts|GPU)
	if d := gpu.Strength().Detail; !strings.Contains(d, "win32k") || !strings.Contains(d, "nodyncode") {
		t.Fatalf("GPU-only process missing strict locks: %s", d)
	}
	if got := ask(t, gpu, []byte("echo:gpu")); string(got) != "gpu" {
		t.Fatalf("echo: %q", got)
	}
}
