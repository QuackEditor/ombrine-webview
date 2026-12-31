package engine

import (
	"net/url"
	"testing"

	"browser/netload"
	"browser/profile"
	"browser/rtc"
	"browser/rtc/pc"
)

func TestBrowserRTCContainerPermissions(t *testing.T) {
	SetRTCNet(pc.SystemNet())
	defer SetRTCNet(nil)
	root := profile.OpenInMemory()
	defer root.Close()
	work, err := root.Containers().Open("work")
	if err != nil {
		t.Fatal(err)
	}
	// Keep permission assertions independent of the test runner's proxy settings.
	shared := rtc.DefaultPrefs()
	shared.DirectUDPWithProxy = true
	if err := root.Prefs().SetExtra(rtc.PrefsKey, shared.Marshal()); err != nil {
		t.Fatal(err)
	}
	const origin = "https://example.test"
	u, _ := url.Parse(origin)
	for _, kind := range []string{PermissionCamera, PermissionMicrophone} {
		if err := SetMediaPermission(root.PermissionPrefs(), origin, kind, profile.ToggleAllow); err != nil {
			t.Fatal(err)
		}
	}
	env := BrowserRTCEnv(work, u, origin, origin, netload.AddressPublic, nil)
	if env == nil {
		t.Fatal("nil environment")
	}
	if p := env.Policy(); !p.MDNSHost || p.IPHandling == rtc.AllInterfaces {
		t.Fatal("root media grants leaked into container")
	}
	if err := SetBlockLocalDevices(work.PermissionPrefs(), origin, true); err != nil {
		t.Fatal(err)
	}
	if p := env.Policy(); !p.DisableMDNS || !p.Blocked("192.168.1.1", 5000, "candidate") {
		t.Fatal("container restriction ignored")
	}
	if err := SetBlockLocalDevices(work.PermissionPrefs(), origin, false); err != nil {
		t.Fatal(err)
	}
	if err := SetMediaPermission(work.PermissionPrefs(), origin, PermissionCamera, profile.ToggleAllow); err != nil {
		t.Fatal(err)
	}
	if p := env.Policy(); p.MDNSHost || p.IPHandling != rtc.AllInterfaces {
		t.Fatal("container grant ignored")
	}
	prefs := rtc.DefaultPrefs()
	prefs.IPHandling = rtc.IPHandlingDisableNonProxiedUDP
	if err := root.Prefs().SetExtra(rtc.PrefsKey, prefs.Marshal()); err != nil {
		t.Fatal(err)
	}
	if env.Policy().IPHandling != rtc.ProxiedOnly {
		t.Fatal("shared WebRTC preference ignored")
	}
}

func TestRTCBlockedNumericHosts(t *testing.T) {
	for _, proxy := range []bool{false, true} {
		for _, kind := range []string{"stun", "turn", "candidate"} {
			for _, host := range []string{"127.1", "2130706433", "0x7f000001", "0177.0.0.1", "127.0.0.1.", "127.1.", "192.168.1", "0xc0a80101", "0251.0376.0251.0376"} {
				if !rtcBlocked(netload.AddressPublic, host, 3478, kind, true, proxy) {
					t.Errorf("restricted accepted %s (%s proxy=%v)", host, kind, proxy)
				}
				if kind != "candidate" && !rtcBlocked(netload.AddressPublic, host, 3478, kind, false, proxy) {
					t.Errorf("public accepted %s (%s proxy=%v)", host, kind, proxy)
				}
			}
			if !rtcBlocked(netload.AddressLoopback, "0xa9fea9fe", 3478, kind, false, proxy) {
				t.Error("metadata allowed")
			}
			if !rtcBlocked(netload.AddressPublic, "4294967296", 3478, kind, false, proxy) {
				t.Error("invalid numeric host allowed")
			}
			if rtcBlocked(netload.AddressLoopback, "127.1", 3478, kind, false, proxy) {
				t.Error("loopback document lost loopback access")
			}
			if rtcBlocked(netload.AddressPublic, "0xcb007101", 3478, kind, false, proxy) {
				t.Error("public numeric address blocked")
			}
		}
		if rtcBlocked(netload.AddressPublic, "turn.example", 3478, "turn", false, proxy) {
			t.Error("changed unresolved TURN hostname policy")
		}
	}
}
