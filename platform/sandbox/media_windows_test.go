//go:build windows && !nogpu

package sandbox

import (
	"browser/platform/helper"
	"slices"
	"testing"
)

func TestMediaLockSteps(t *testing.T) {
	for _, c := range []Cap{VideoDecode, VideoEncode, GPU | VideoDecode} {
		steps := lockSteps(c)
		if slices.Contains(steps, helper.LockWin32k) || slices.Contains(steps, helper.LockNoDynCode) {
			t.Fatalf("media driver blocked: %v", steps)
		}
	}
}
