package host

import (
	"browser/engine"
	"browser/netload"
	"browser/platform/sandbox"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"net/url"
	"testing"
	"time"
)

func TestHardwarePolicySelection(t *testing.T) {
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "")
	p := profile.OpenInMemory()
	defer p.Close()
	engine.SetHWVideoMode(p.Prefs(), engine.HWVideoOff)
	raw := "https://example.test/"
	if got := HardwareCaps(p, raw); got != 0 {
		t.Fatalf("strict got %v", got)
	}
	engine.SetGPUPermission(p.PermissionPrefs(), "example.test", profile.ToggleAllow)
	if got := HardwareCaps(p, raw); got != sandbox.AvailableHardwareCaps(sandbox.GPU) {
		t.Fatalf("allowed got %v", got)
	}
	for _, u := range []string{"https://other.test/", "about:blank", "data:text/html,x", "view-source:" + raw} {
		if got := HardwareCaps(p, u); got != 0 {
			t.Errorf("%q got %v", u, got)
		}
	}
	engine.SetHWVideoMode(p.Prefs(), engine.HWVideoSites)
	engine.SetHWVideoPermission(p.PermissionPrefs(), "example.test", profile.ToggleAllow)
	if got := HardwareCaps(p, raw); got != sandbox.AvailableHardwareCaps(sandbox.GPU|sandbox.VideoDecode|sandbox.VideoEncode) {
		t.Fatalf("media allowed got %v", got)
	}
}

func TestHardwarePolicyGrantRequiresReplacement(t *testing.T) {
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "")
	p := profile.OpenInMemory()
	defer p.Close()
	engine.SetHWVideoMode(p.Prefs(), engine.HWVideoOff)
	u, _ := url.Parse("https://example.test/")
	swaps := 0
	tab := &Tab{o: Options{Profile: p, OnPolicyNavigation: func(raw string, _ *Opener, _ bool) {
		swaps++
		if raw != u.String() {
			t.Errorf("bad URL %s", raw)
		}
	}}}
	if !tab.AcceptHardwareNavigation(u, nil, false) {
		t.Fatal("strict navigation refused")
	}
	engine.SetGPUPermission(p.PermissionPrefs(), "example.test", profile.ToggleAllow)
	if HardwareCaps(p, u.String()) == 0 {
		t.Skip("no hardware backend")
	}
	for i := 0; i < 100; i++ {
		if tab.AcceptHardwareNavigation(u, nil, false) {
			t.Fatal("strict process widened after grant")
		}
	}
	if swaps != 1 || tab.caps != 0 {
		t.Fatalf("swaps %d caps %v", swaps, tab.caps)
	}
	replacement := &Tab{o: Options{Profile: p}, caps: HardwareCaps(p, u.String())}
	if !replacement.AcceptHardwareNavigation(u, nil, false) {
		t.Fatal("replacement refused")
	}
	other, _ := url.Parse("https://other.test/")
	if replacement.AcceptHardwareNavigation(other, nil, false) {
		t.Fatal("unapproved site entered GPU process")
	}
}

type hardwareReply struct {
	b   []byte
	err string
}
type hardwareResponder struct{ done chan hardwareReply }

func (r hardwareResponder) Reply(_ wire.Kind, b []byte) error {
	r.done <- hardwareReply{b: b}
	return nil
}
func (r hardwareResponder) Error(e string) error      { r.done <- hardwareReply{err: e}; return nil }
func (r hardwareResponder) Stream() wire.StreamWriter { return nil }
func (r hardwareResponder) Canceled() <-chan struct{} { return nil }
func TestHardwarePolicyRefusals(t *testing.T) {
	n := broker.NewNet(nil, netload.NewLoader())
	tab := &Tab{net: n}
	ask := func(b []byte) hardwareReply {
		t.Helper()
		r := hardwareResponder{make(chan hardwareReply, 1)}
		tab.hardwarePolicy(wire.Msg{Kind: proto.KHardwarePolicy, Payload: b}, r)
		select {
		case v := <-r.done:
			return v
		case <-time.After(2 * time.Second):
			t.Fatal("handler hung")
		}
		return hardwareReply{}
	}
	if ask(make([]byte, 65536)).err == "" {
		t.Fatal("oversized request accepted")
	}
	if ask(proto.EncodeHardwarePolicy(42)).err == "" {
		t.Fatal("forged document accepted")
	}
	id, err := n.CommitLocal()
	if err != nil {
		t.Fatal(err)
	}
	if got := ask(proto.EncodeHardwarePolicy(uint64(id))); got.err != "" || len(got.b) != 1 || got.b[0] != 0 {
		t.Fatalf("strict document got %+v", got)
	}
	tab.hardwareMu.Lock()
	tab.hardwareAt = time.Now()
	tab.hardwareN = 128
	tab.hardwareMu.Unlock()
	if ask(proto.EncodeHardwarePolicy(uint64(id))).err == "" {
		t.Fatal("rate limit bypassed")
	}
	tab.hardwareMu.Lock()
	tab.hardwareN = 0
	tab.hardwareMu.Unlock()
	tab.hardwareBusy.Store(true)
	if ask(proto.EncodeHardwarePolicy(uint64(id))).err == "" {
		t.Fatal("worker bound bypassed")
	}
	tab.hardwareBusy.Store(false)
	n.Docs.Remove(id)
	if ask(proto.EncodeHardwarePolicy(uint64(id))).err == "" {
		t.Fatal("revoked document accepted")
	}
}
