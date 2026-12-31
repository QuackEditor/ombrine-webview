//go:build nogpu

package host

import "testing"

func TestNogpuNativeHardwareDisabled(t *testing.T) {
	if tabNativeHardware() {
		t.Fatal("nogpu build reports a native hardware backend")
	}
}
