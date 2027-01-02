//go:build !linux || android || nogpu

package tab

import (
	"browser/platform/sandbox"
	"browser/webapi"
)

func prepareGPU(c *sandbox.Child) error { webapi.SetTabGPU(nil); return nil }

func gpuContextCount() int { return 0 }
