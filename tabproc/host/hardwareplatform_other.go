//go:build !linux && !nogpu

package host

func tabNativeHardware() bool { return true }
