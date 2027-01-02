//go:build linux

package sandbox

import (
	"browser/platform/helper"
	"errors"
	"testing"
)

func TestHardwareUnavailableFailsClosed(t *testing.T) {
	oldGPU, oldMedia := detectTabGPU, detectTabMedia
	defer func() { detectTabGPU, detectTabMedia = oldGPU, oldMedia }()
	for _, failure := range []bool{false, true} {
		detect := func() (*helper.Policy, error) {
			if failure {
				return nil, errors.New("no device/driver")
			}
			return &helper.Policy{ReadOnly: []string{"/unavailable-driver"}}, nil
		}
		detectTabGPU, detectTabMedia = detect, detect
		for _, caps := range []Cap{GPU, VideoDecode, VideoEncode, GPU | VideoDecode | VideoEncode} {
			p, err := policyFor(ReadFonts | caps)
			if err != nil {
				t.Fatal(err)
			}
			if !p.NoExec || len(p.DevNodes) != 0 {
				t.Fatalf("unavailable %v widened policy: %+v", caps, p)
			}
			if AvailableHardwareCaps(caps) != 0 {
				t.Fatalf("browser granted unavailable %v", caps)
			}
			for _, path := range p.ReadOnly {
				if path == "/unavailable-driver" {
					t.Fatal("empty backend added driver files")
				}
			}
			t.Setenv(tabHardwareEnv, "")
			if childHardwareCaps(caps) != 0 {
				t.Fatal("tab initialized unavailable hardware")
			}
		}
	}
}

func TestHardwareRealizedCaps(t *testing.T) {
	if !tabHardwareBuilt {
		t.Skip("hardware disabled")
	}
	oldGPU, oldMedia := detectTabGPU, detectTabMedia
	defer func() { detectTabGPU, detectTabMedia = oldGPU, oldMedia }()
	detectTabGPU = func() (*helper.Policy, error) { return &helper.Policy{DevNodes: []string{"/dev/dri/renderD128"}}, nil }
	detectTabMedia = func() (*helper.Policy, error) { return &helper.Policy{}, nil }
	caps := GPU | VideoDecode | VideoEncode
	if got := AvailableHardwareCaps(caps); got != GPU {
		t.Fatalf("browser caps %v", got)
	}
	p, err := policyFor(caps)
	if err != nil || p.NoExec || len(p.DevNodes) != 1 {
		t.Fatalf("realized policy %+v: %v", p, err)
	}
	t.Setenv(tabHardwareEnv, GPU.String())
	if childHardwareCaps(caps) != GPU {
		t.Fatal("tab caps disagree with realized policy")
	}
	// Stage 1 can only remove launch authority.
	if childHardwareCaps(VideoDecode) != 0 {
		t.Fatal("stage 1 widened launch authority")
	}
}

func TestNogpuHardwarePolicyStrict(t *testing.T) {
	if tabHardwareBuilt {
		t.Skip("hardware build")
	}
	p, err := policyFor(GPU | VideoDecode | VideoEncode)
	if err != nil || !p.NoExec || len(p.DevNodes) != 0 {
		t.Fatalf("disabled backend policy %+v: %v", p, err)
	}
}
