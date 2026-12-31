package ice

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"browser/rtc"
	"browser/rtc/mdns"
)

// countingMDNSNet tracks whether ListenMulticast is ever called.
type countingMDNSNet struct {
	rtc.Net
	mcastCalls atomic.Int32
}

func (n *countingMDNSNet) ListenMulticast(group netip.AddrPort, ifaces []string) (mdns.MulticastConn, error) {
	n.mcastCalls.Add(1)
	return nil, rtc.ErrPolicy
}

// TestSecProxiedOnlyAndRelayOnlyNoMDNS verifies that AddRemoteCandidate never
// triggers LAN mDNS UDP multicast lookups under ProxiedOnly or RelayOnly.
func TestSecProxiedOnlyAndRelayOnlyNoMDNS(t *testing.T) {
	for _, tc := range []struct {
		name string
		pol  rtc.Policy
	}{
		{"ProxiedOnly", rtc.Policy{IPHandling: rtc.ProxiedOnly}},
		{"RelayOnly", rtc.Policy{RelayOnly: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, 1)
			h := e.host(nil, "a", "198.51.100.1", time.Millisecond)
			mn := &countingMDNSNet{Net: h}
			mc, err := mdns.Open(mn, mdns.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			defer mc.Close()
			a, err := NewAgent(Config{
				Controlling: true,
				Ufrag:       "ufrag1",
				Pwd:         "passwordpassword123456",
				Policy:      tc.pol,
				Net:         h,
				Clock:       e.clk,
				MDNS:        mc,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()

			c, err := ParseCandidate("candidate:1 1 udp 2122260223 12345678-1234-4123-8123-123456789abc.local 5000 typ host")
			if err != nil {
				t.Fatal(err)
			}
			if err := a.AddRemoteCandidate(c); !errors.Is(err, rtc.ErrPolicy) {
				t.Fatalf("%s AddRemoteCandidate(mDNS) err = %v, want rtc.ErrPolicy", tc.name, err)
			}
			if got := mn.mcastCalls.Load(); got != 0 {
				t.Fatalf("%s triggered %d mDNS multicast ListenMulticast calls", tc.name, got)
			}
		})
	}
}

// TestSecMDNSMaxRemoteCandidatesCap verifies that remote mDNS candidate
// batching cannot bypass Limits.MaxRemoteCandidates.
func TestSecMDNSMaxRemoteCandidatesCap(t *testing.T) {
	e := newEnv(t, 2)
	h := e.host(nil, "a", "198.51.100.1", time.Millisecond)
	mn := &countingMDNSNet{Net: h}
	mc, err := mdns.Open(mn, mdns.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer mc.Close()

	lim := rtc.DefaultLimits()
	lim.MaxRemoteCandidates = 4
	a, err := NewAgent(Config{
		Controlling: true,
		Ufrag:       "ufrag2",
		Pwd:         "passwordpassword123456",
		Net:         h,
		Clock:       e.clk,
		Limits:      lim,
		MDNS:        mc,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	accepted := 0
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("12345678-1234-4123-8123-123456789a0%d.local", i)
		for p := 5000; p < 5004; p++ {
			c, err := ParseCandidate(fmt.Sprintf("candidate:1 1 udp 2122260223 %s %d typ host", name, p))
			if err != nil {
				t.Fatal(err)
			}
			if err := a.AddRemoteCandidate(c); err == nil {
				accepted++
			}
		}
	}
	totalPending := 0
	for _, list := range a.mdnsWait {
		totalPending += len(list)
	}
	if totalPending > lim.MaxRemoteCandidates {
		t.Fatalf("mdnsWait buffered %d candidates exceeding MaxRemoteCandidates=%d (accepted=%d)",
			totalPending, lim.MaxRemoteCandidates, accepted)
	}
}

// TestSecSrflxRefusedAddrsRejected verifies that addSrflx rejects cloud
// metadata, loopback (when AllowLoopback=false), and Policy.Block addresses.
func TestSecSrflxRefusedAddrsRejected(t *testing.T) {
	e := newEnv(t, 3)
	h := e.host(nil, "a", "198.51.100.1", time.Millisecond)
	a, err := NewAgent(Config{
		Controlling: true,
		Ufrag:       "ufrag3",
		Pwd:         "passwordpassword123456",
		Policy: rtc.Policy{
			AllowLoopback: false,
			Block: func(host string, port uint16, kind string) bool {
				return host == "203.0.113.99"
			},
		},
		Net:   h,
		Clock: e.clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Gather()
	_ = a.Events()

	var sock *udpSock
	for _, s := range a.socks {
		sock = s
		break
	}
	if sock == nil {
		t.Fatal("no UDP socket gathered")
	}
	u := serverURL{raw: "stun:198.51.100.2:3478", host: "198.51.100.2", port: 3478}
	for _, bad := range []netip.AddrPort{
		netip.MustParseAddrPort("169.254.169.254:80"),
		netip.MustParseAddrPort("127.0.0.1:443"),
		netip.MustParseAddrPort("224.0.0.1:5353"),
		netip.MustParseAddrPort("0.0.0.0:0"),
		netip.MustParseAddrPort("203.0.113.99:5000"),
	} {
		a.addSrflx(sock, bad, u)
	}
	for _, ev := range a.Events() {
		if ev.Kind == EventLocalCandidate && ev.Candidate.Type == ServerReflexive {
			t.Fatalf("addSrflx published refused srflx candidate: %v", ev.Candidate.Addr)
		}
	}
}

// TestSecCandidateCRLFRejected verifies that ParseCandidate rejects embedded
// CR/LF characters so candidates cannot inject arbitrary SDP lines.
func TestSecCandidateCRLFRejected(t *testing.T) {
	for _, bad := range []string{
		"candidate:1 1 udp 1 1.2.3.4 9999 typ host\r\na=fingerprint:sha-256 AA",
		"candidate:1 1 udp 1 1.2.3.4 9999 typ host\na=setup:active",
		"candidate:1 1 udp 1 1.2.3.4 9999 typ host\ra=mid:0",
	} {
		if _, err := ParseCandidate(bad); err == nil {
			t.Fatalf("ParseCandidate accepted CRLF-containing candidate: %q", bad)
		}
	}
}

// TestSecInboxByteCapAndMDNSBudgetRelease verifies that:
// 1. inbox enforces a byte budget in addition to item count.
// 2. closeSock releases ResMDNSNames from Budget when removing a host candidate.
func TestSecInboxByteCapAndMDNSBudgetRelease(t *testing.T) {
	var q inbox
	for i := 0; i < 200; i++ {
		q.push(inItem{kind: itemStream, data: make([]byte, 64<<10)})
	}
	var totalBytes int
	for _, it := range q.take(nil) {
		totalBytes += len(it.data)
	}
	if totalBytes > 4<<20 {
		t.Fatalf("inbox buffered %d bytes (> %d)", totalBytes, 4<<20)
	}

	e := newEnv(t, 4)
	h := e.host(nil, "a", "10.0.0.5", time.Millisecond)
	bus := &mbus{}
	mn := &mnet{Host: h, bus: bus, self: netip.MustParseAddr("10.0.0.5")}
	mc, err := mdns.Open(mn, mdns.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer mc.Close()
	lim := rtc.DefaultLimits()
	bud := rtc.NewBudget(nil, rtc.PeerConnectionCaps(lim))
	a, err := NewAgent(Config{
		Controlling: true,
		Ufrag:       "ufrag4",
		Pwd:         "passwordpassword123456",
		Policy:      rtc.Policy{IPHandling: rtc.DefaultRouteAndPrivate, MDNSHost: true},
		Net:         h,
		Clock:       e.clk,
		Limits:      lim,
		Budget:      bud,
		MDNS:        mc,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Gather()
	if used := bud.Used(rtc.ResMDNSNames); used == 0 {
		t.Fatalf("expected ResMDNSNames > 0 after mDNS gather")
	}
	for _, s := range a.socks {
		a.closeSock(s)
	}
	if used := bud.Used(rtc.ResMDNSNames); used != 0 {
		t.Fatalf("closeSock leaked ResMDNSNames: used=%d after all sockets closed", used)
	}
}

// dnsSpyNet resolves locally and records the IP and TLS identity given to Net.
// DialProxiedHost is a trap for the former unchecked-hostname path.
type dnsSpyNet struct {
	rtc.Net
	resolves atomic.Int32
	dialHost atomic.Int32
	addrs    []netip.Addr
	err      error
	dialCh   chan turnDial
}

type turnDial struct {
	remote   netip.AddrPort
	name     string
	required bool
}

func (n *dnsSpyNet) Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	n.resolves.Add(1)
	return n.addrs, n.err
}

func (n *dnsSpyNet) DialProxiedHost(context.Context, string, uint16, bool) (net.Conn, error) {
	n.dialHost.Add(1)
	return nil, rtc.ErrClosed
}

func (n *dnsSpyNet) DialTCP(ctx context.Context, _ netip.Addr, remote netip.AddrPort) (net.Conn, error) {
	n.dialCh <- turnDial{remote: remote, required: rtc.ProxyRequired(ctx)}
	return nil, rtc.ErrClosed
}

func (n *dnsSpyNet) DialTLS(ctx context.Context, remote netip.AddrPort, name string) (net.Conn, error) {
	n.dialCh <- turnDial{remote: remote, name: name, required: rtc.ProxyRequired(ctx)}
	return nil, rtc.ErrClosed
}

func TestSecProxiedOnlyTURNLocalResolution(t *testing.T) {
	for _, tc := range []struct {
		name, url, tlsName string
		resolveErr         error
		empty              bool
		blocked            bool
		wantDial           bool
	}{
		{name: "tcp", url: "turn:turn.example:8080?transport=tcp", wantDial: true},
		{name: "tls", url: "turns:turn.example:443", tlsName: "turn.example", wantDial: true},
		{name: "dns failure", url: "turns:turn.example:443", resolveErr: rtc.ErrPolicy},
		{name: "empty DNS answer", url: "turns:turn.example:443", empty: true},
		{name: "blocked name", url: "turns:turn.example:443", blocked: true},
		{name: "bad port", url: "turn:turn.example:25?transport=tcp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, 5)
			spy := &dnsSpyNet{Net: e.host(nil, "a", "198.51.100.1", time.Millisecond),
				addrs: []netip.Addr{addr("10.0.0.1"), addr("203.0.113.1")}, err: tc.resolveErr, dialCh: make(chan turnDial, 4)}
			if tc.empty {
				spy.addrs = nil
			}
			checked := false
			a, err := NewAgent(Config{Net: spy, Clock: e.clk, Ufrag: "ufrag5", Pwd: "passwordpassword123456",
				Policy: rtc.Policy{IPHandling: rtc.ProxiedOnly, Block: func(host string, _ uint16, _ string) bool {
					if host == "203.0.113.1" {
						checked = true
					}
					return host == "10.0.0.1" || tc.blocked
				}}, Servers: []Server{{URLs: []string{tc.url}, Username: "u", Credential: "p"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			a.Gather()
			deadline := time.Now().Add(2 * time.Second)
			for len(a.resolving) > 0 && time.Now().Before(deadline) {
				a.Poll(e.clk.Now())
				time.Sleep(time.Millisecond)
			}
			if len(a.resolving) > 0 {
				t.Fatal("resolution did not finish")
			}
			// Close joins every dial goroutine before inspecting the spy.
			a.Close()
			if spy.dialHost.Load() != 0 {
				t.Fatal("unchecked hostname dial")
			}
			if !tc.wantDial {
				if len(spy.dialCh) != 0 {
					t.Fatal("refused server dialed")
				}
				if (tc.resolveErr != nil || tc.empty) && !a.warned["ice: resolving a server name failed"] {
					t.Fatal("missing ICE error")
				}
				if tc.resolveErr != nil || tc.empty {
					found := false
					for _, ev := range a.Events() {
						found = found || ev.Kind == EventServerError && ev.URL == tc.url
					}
					if !found {
						t.Fatal("missing ICE server error event")
					}
				}
				return
			}
			if spy.resolves.Load() != 1 || !checked {
				t.Fatal("dial without local resolution and policy check")
			}
			select {
			case d := <-spy.dialCh:
				if d.remote.Addr() != addr("203.0.113.1") || d.name != tc.tlsName || !d.required {
					t.Fatalf("dial = %+v", d)
				}
			default:
				t.Fatal("no checked IP dial")
			}
		})
	}
}

// TestSecFrame4571RejectsOversized verifies that frame4571 rejects payloads
// exceeding 65535 bytes instead of silently truncating them.
func TestSecFrame4571RejectsOversized(t *testing.T) {
	if framed, ok := frame4571(make([]byte, maxStreamMsg+1)); ok || framed != nil {
		t.Fatalf("frame4571 silently truncated oversized payload (%d bytes -> %d bytes)", maxStreamMsg+1, len(framed))
	}
	if framed, ok := frame4571([]byte("ok")); !ok || len(framed) != 4 {
		t.Fatalf("frame4571 failed on valid payload: ok=%v len=%d", ok, len(framed))
	}
}
