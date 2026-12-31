package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/rtc"
	"browser/rtc/pc"
	"browser/tabproc/broker"
)

func TestRTCTrafficBounds(t *testing.T) {
	b := &rtcTraffic{}
	if !b.take(3<<20) || b.take(1) {
		t.Fatal("byte bound")
	}
	b.at = time.Now().Add(-2 * time.Second)
	for i := 0; i < 12000; i++ {
		if !b.take(0) {
			t.Fatal(i)
		}
	}
	if b.take(0) || b.take(-1) {
		t.Fatal("packet bound")
	}
}
func TestRTCAuthority(t *testing.T) {
	engine.SetRTCNet(pc.SystemNet())
	defer engine.SetRTCNet(nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := netload.ParseURL(srv.URL)
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	d, _ := n.Docs.Top()
	snapshot := d
	snapshot.AddressSpace = netload.AddressPublic
	if n.DocumentAddressSpace(snapshot) != netload.AddressPublic {
		t.Fatal("committed address space changed with resolver state")
	}
	tab := &Tab{net: n}
	for _, id := range []broker.DocID{0, 1 << 63} {
		if tab.rtcEnvironment(id) != nil {
			t.Fatal("foreign document")
		}
	}
	env := tab.rtcEnvironment(d.ID)
	if env == nil {
		t.Fatal("own denied")
	}
	if !env.Policy().MDNSHost {
		t.Fatal("host address privacy disabled without a capture grant")
	}
	insecureURL, _ := netload.ParseURL("http://public.example/")
	if engine.BrowserRTCEnv(nil, insecureURL, "http://public.example", "http://public.example", netload.AddressLoopback, nil) != nil {
		t.Fatal("loopback DNS target promoted an insecure public origin")
	}
	publicURL, _ := netload.ParseURL("https://public.example/")
	publicEnv := engine.BrowserRTCEnv(nil, publicURL, "https://public.example", "https://public.example", netload.AddressPublic, nil)
	if publicEnv == nil {
		t.Fatal("public secure document denied")
	}
	policy := publicEnv.Policy()
	for _, target := range []struct{ host, kind string }{{"127.0.0.1", "candidate"}, {"169.254.169.254", "candidate"}, {"192.168.1.1", "turn"}} {
		if !policy.Blocked(target.host, 3478, target.kind) {
			t.Fatal("destination allowed", target)
		}
	}
	n.Docs.Remove(d.ID)
	if tab.rtcEnvironment(d.ID) != nil {
		t.Fatal("revoked document")
	}
}

type rtcNoProxy struct{ rtc.Net }

func TestRTCProxyCapability(t *testing.T) {
	out, in := &rtcTraffic{}, &rtcTraffic{}
	if _, ok := boundRTCNet(rtcNoProxy{pc.SystemNet()}, out, in).(rtc.ProxyHostDialer); ok {
		t.Fatal("invented hostname proxy capability")
	}
	if _, ok := boundRTCNet(pc.SystemNet(), out, in).(rtc.ProxyHostDialer); !ok {
		t.Fatal("lost hostname proxy capability")
	}
}
