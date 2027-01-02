package pc_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/profile"
	"browser/rtc"
	"browser/rtc/ice"
	"browser/rtc/pc"
)

// The browser policy and ICE implementation are shared by tab-process and
// single-process calls. Use the real CONNECT writer with an in-memory proxy.
type turnResolver struct {
	rtc.Net
	addrs []netip.Addr
	err   error
	calls atomic.Int32
}

func (n *turnResolver) Resolve(context.Context, string) ([]netip.Addr, error) {
	n.calls.Add(1)
	return n.addrs, n.err
}
func (n *turnResolver) DialProxiedHost(context.Context, string, uint16, bool) (net.Conn, error) {
	panic("TURN must never dial an unresolved hostname")
}

func TestTURNProxyResolvedAddressPolicy(t *testing.T) {
	engine.SetRTCNet(pc.SystemNet())
	defer engine.SetRTCNet(nil)
	for _, tc := range []struct {
		name       string
		ips        []string
		dnsErr     error
		space      netload.AddressSpace
		restricted bool
		want       string
	}{
		{name: "loopback", ips: []string{"127.0.0.1"}},
		{name: "metadata", ips: []string{"169.254.169.254"}},
		{name: "private", ips: []string{"192.168.1.1"}},
		{name: "link local", ips: []string{"169.254.1.1"}},
		{name: "IPv6 loopback", ips: []string{"::1"}},
		{name: "IPv6 private", ips: []string{"fd00::1"}},
		{name: "mapped private", ips: []string{"::ffff:10.0.0.1"}},
		{name: "public", ips: []string{"8.8.8.8"}, want: "8.8.8.8:8080"},
		{name: "public IPv6", ips: []string{"2001:4860:4860::8888"}, want: "[2001:4860:4860::8888]:8080"},
		{name: "mixed", ips: []string{"127.0.0.1", "169.254.169.254", "10.0.0.1", "8.8.8.8"}, want: "8.8.8.8:8080"},
		{name: "DNS failure", dnsErr: rtc.ErrPolicy},
		{name: "partial DNS failure", ips: []string{"8.8.8.8"}, dnsErr: rtc.ErrPolicy},
		{name: "private document", space: netload.AddressPrivate, ips: []string{"192.168.1.1"}, want: "192.168.1.1:8080"},
		{name: "restricted private document", space: netload.AddressPrivate, restricted: true, ips: []string{"192.168.1.1"}},
		{name: "restricted public server", restricted: true, ips: []string{"8.8.8.8"}, want: "8.8.8.8:8080"},
		{name: "loopback document", space: netload.AddressLoopback, ips: []string{"127.0.0.1"}, want: "127.0.0.1:8080"},
		{name: "restricted loopback document", space: netload.AddressLoopback, restricted: true, ips: []string{"127.0.0.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, _ := url.Parse("https://public.example/")
			prof := profile.OpenInMemory()
			defer prof.Close()
			if tc.restricted {
				if err := engine.SetBlockLocalDevices(prof.PermissionPrefs(), u.String(), true); err != nil {
					t.Fatal(err)
				}
			}
			space := tc.space
			if space == netload.AddressUnknown {
				space = netload.AddressPublic
			}
			env := engine.BrowserRTCEnv(prof, u, u.String(), u.String(), space, nil)
			policy := env.Policy()
			policy.IPHandling = rtc.ProxiedOnly
			var checked []string
			var approved atomic.Value
			block := policy.Block
			policy.Block = func(host string, port uint16, kind string) bool {
				checked = append(checked, host)
				blocked := block(host, port, kind)
				if _, err := netip.ParseAddr(host); err == nil && !blocked {
					approved.Store(host)
				}
				return blocked
			}
			var dials atomic.Int32
			targets := make(chan string, 2)
			var wg sync.WaitGroup
			dial := func(ctx context.Context, network, address string) (net.Conn, error) {
				dials.Add(1)
				if approved.Load() == nil {
					t.Error("proxy dial before resolved address policy check")
				}
				if address != "proxy.invalid:8080" {
					return nil, rtc.ErrPolicy
				}
				c, proxy := net.Pipe()
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer proxy.Close()
					proxy.SetDeadline(time.Now().Add(2 * time.Second))
					req, err := http.ReadRequest(bufio.NewReader(proxy))
					if err == nil {
						targets <- req.Host
						io.WriteString(proxy, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
					}
				}()
				return c, nil
			}
			n := &turnResolver{Net: pc.ProxiedNetForTest(dial, func(netip.AddrPort) (*url.URL, error) {
				return &url.URL{Scheme: "http", Host: "proxy.invalid:8080"}, nil
			}), err: tc.dnsErr}
			for _, ip := range tc.ips {
				n.addrs = append(n.addrs, netip.MustParseAddr(ip))
			}
			a, err := ice.NewAgent(ice.Config{Net: n, Clock: rtc.SystemClock, Policy: policy, Ufrag: "abcd", Pwd: "abcdefghijklmnopqrstuv",
				Servers: []ice.Server{{URLs: []string{"turn:loopback.attacker.example:8080?transport=tcp"}, Username: "u", Credential: "p"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			a.Gather()
			deadline := time.Now().Add(3 * time.Second)
			done := false
			for !done && time.Now().Before(deadline) {
				a.Poll(time.Now())
				for _, ev := range a.Events() {
					if ev.Kind == ice.EventGatheringState && ev.Gathering == ice.GatheringComplete {
						done = true
					}
				}
				time.Sleep(time.Millisecond)
			}
			a.Close()
			wg.Wait()
			if !done {
				t.Fatal("gathering did not complete")
			}
			if n.calls.Load() != 1 {
				t.Fatalf("local resolutions = %d", n.calls.Load())
			}
			if tc.want == "" {
				if dials.Load() != 0 {
					t.Fatal("proxy dialed for refused destination")
				}
			} else {
				select {
				case target := <-targets:
					if target != tc.want {
						t.Fatalf("CONNECT = %s, want %s", target, tc.want)
					}
					host, _, _ := net.SplitHostPort(target)
					if !strings.Contains(strings.Join(checked, ","), host) {
						t.Fatalf("destination not checked: %v", checked)
					}
				default:
					t.Fatal("no CONNECT")
				}
			}
		})
	}
}
