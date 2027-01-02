//go:build darwin && !ios && !nogpu

package sandbox

import "testing"

func TestGPUOnlyHasNoMacDriverGrants(t *testing.T) {
	if rules := lockSteps(GPU); len(rules) != 0 {
		t.Fatalf("GPU-only rules: %v", rules)
	}
	if AvailableHardwareCaps(GPU) != 0 {
		t.Fatal("no tab GPU backend")
	}
}
