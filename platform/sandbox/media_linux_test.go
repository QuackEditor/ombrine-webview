//go:build linux && !android && !nogpu

package sandbox

import (
	"strings"
	"testing"
)

func TestHardwarePolicyIsolation(t *testing.T) {
	strict, err := policyFor(ReadFonts)
	if err != nil {
		t.Fatal(err)
	}
	if !strict.NoExec {
		t.Fatal("strict policy allows executable memory")
	}
	for _, n := range strict.DevNodes {
		if strings.Contains(n, "/dri/") {
			t.Fatalf("strict policy exposes %s", n)
		}
	}
	for _, c := range []Cap{GPU, VideoDecode | VideoEncode, GPU | VideoDecode | VideoEncode} {
		p, err := policyFor(ReadFonts | c)
		if err != nil {
			t.Fatal(err)
		}
		if p.NoExec != (AvailableHardwareCaps(c) == 0) {
			t.Fatalf("%v executable memory disagrees with available hardware", c)
		}
		for _, n := range p.DevNodes {
			if strings.HasPrefix(n, "/dev/dri/card") {
				t.Fatalf("primary GPU node exposed: %s", n)
			}
		}
	}
}
