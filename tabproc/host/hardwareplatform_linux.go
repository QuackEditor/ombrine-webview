//go:build linux && !nogpu

package host

import "browser/platform/helper"

// Android keeps the shell's codec path and the strict reduced tab sandbox.
func tabNativeHardware() bool { return helper.ReducedMode() != helper.ModeSeccompOnly }
