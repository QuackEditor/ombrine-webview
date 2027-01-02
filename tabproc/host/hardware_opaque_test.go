package host

import (
	"browser/platform/sandbox"
	"net/url"
	"testing"
)

func TestOpaqueHardwareNavigation(t *testing.T) {
	for _, raw := range []string{"https://youtube.com/", "view-source:https://youtube.com/", "about:blank"} {
		u, _ := url.Parse(raw)
		strict := &Tab{}
		if !strict.AcceptHardwareNavigation(u, nil, true) {
			t.Fatalf("strict refused opaque %s", raw)
		}
		calls := 0
		wide := &Tab{caps: sandbox.GPU, o: Options{OnPolicyNavigation: func(got string, _ *Opener, opaque bool) {
			calls++
			if got != raw || !opaque {
				t.Fatalf("opaque replacement %s, %v", got, opaque)
			}
		}}}
		if wide.AcceptHardwareNavigation(u, nil, true) || calls != 1 {
			t.Fatalf("widened accepted opaque %s", raw)
		}
	}
}
