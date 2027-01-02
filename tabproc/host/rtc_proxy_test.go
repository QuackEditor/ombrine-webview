package host

import (
	"context"
	"net/netip"
	"testing"

	"browser/rtc"
	"browser/rtc/pc"
)

// The tab traffic wrapper must preserve the browser resolver used to check
// TURN destinations before they are handed to the proxy transport.
func TestRTCProxyResolver(t *testing.T) {
	n := &rtcResolverSpy{Net: pc.SystemNet()}
	wrapped := boundRTCNet(n, &rtcTraffic{}, &rtcTraffic{})
	addrs, err := wrapped.Resolve(context.Background(), "turn.example")
	if err != nil || len(addrs) != 1 || addrs[0].String() != "8.8.8.8" || n.host != "turn.example" {
		t.Fatalf("Resolve = %v, %v; host = %q", addrs, err, n.host)
	}
}

type rtcResolverSpy struct {
	rtc.Net
	host string
}

func (n *rtcResolverSpy) Resolve(_ context.Context, host string) ([]netip.Addr, error) {
	n.host = host
	return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
}
