//go:build windows && !nogpu

package sandbox

import (
	"browser/platform/helper"
	"slices"
	"testing"
)

func TestGPUOnlyKeepsWindowsLocks(t *testing.T) {
	locks := lockSteps(GPU)
	if !slices.Contains(locks, helper.LockWin32k) || !slices.Contains(locks, helper.LockNoDynCode) {
		t.Fatalf("GPU-only locks: %v", locks)
	}
	if AvailableHardwareCaps(GPU) != 0 {
		t.Fatal("no tab GPU backend")
	}
}
