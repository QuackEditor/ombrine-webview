package tab

import "testing"

func TestTabGCConfig(t *testing.T) {
	for _, c := range []struct {
		phys, floor int64
	}{
		{0, 0},               // unknown: gctune's default
		{512 << 20, 8 << 20}, // never under 8 MB
		{2 << 30, 16 << 20},
		{4 << 30, 32 << 20},
		{64 << 30, 32 << 20}, // never over gctune's default
	} {
		got := tabGCConfig(c.phys)
		if got.Floor != c.floor || !got.KeepTHP {
			t.Errorf("phys %d: %+v, want floor %d and KeepTHP", c.phys, got, c.floor)
		}
	}
}
