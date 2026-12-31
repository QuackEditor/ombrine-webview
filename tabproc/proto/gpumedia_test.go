package proto

import "testing"

func TestGPUContextStateBounds(t *testing.T) {
	for _, n := range []uint8{0, 1, 64, 65, 255} {
		b := EncodeState(State{GPUContexts: n}, 1)
		v, _, err := DecodeState(b)
		if n <= 64 {
			if err != nil || v.GPUContexts != n {
				t.Fatalf("%d: %+v %v", n, v, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %d", n)
		}
		if _, _, err := DecodeState(b[:len(b)-1]); err == nil {
			t.Fatal("accepted truncated GPU count")
		}
	}
}

func TestHardwarePolicyWireBounds(t *testing.T) {
	for _, b := range [][]byte{nil, {}, make([]byte, 7), make([]byte, 9), make([]byte, 65536), make([]byte, 8)} {
		if _, err := DecodeHardwarePolicy(b); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
	if id, err := DecodeHardwarePolicy(EncodeHardwarePolicy(42)); err != nil || id != 42 {
		t.Fatal(id, err)
	}
	for bits := 0; bits < 256; bits++ {
		_, _, _, err := DecodeHardwareDecision([]byte{byte(bits)})
		if (err == nil) != (bits < 8) {
			t.Fatal(bits, err)
		}
	}
	for _, b := range [][]byte{nil, {0, 0}, make([]byte, 65536)} {
		if _, _, _, err := DecodeHardwareDecision(b); err == nil {
			t.Fatal("accepted oversized decision")
		}
	}
}
