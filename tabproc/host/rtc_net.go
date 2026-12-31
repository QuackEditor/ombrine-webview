package host

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"browser/rtc"
)

// rtcTraffic is shared by every ICE agent/socket of this tab, including
// STUN checks, TURN framing and proxied TCP/TLS traffic.
type rtcTraffic struct {
	mu             sync.Mutex
	at             time.Time
	bytes, packets int
}

func (b *rtcTraffic) take(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if now.Sub(b.at) >= time.Second {
		b.at = now
		b.bytes = 0
		b.packets = 0
	}
	if n < 0 || n > 3<<20 || b.bytes+n > 3<<20 || b.packets >= 12000 {
		return false
	}
	b.bytes += n
	b.packets++
	return true
}

type rtcBoundNet struct {
	rtc.Net
	budget  *rtcTraffic
	inbound *rtcTraffic
}

func (n rtcBoundNet) ListenUDP(a netip.AddrPort) (rtc.PacketConn, error) {
	c, err := n.Net.ListenUDP(a)
	if err != nil {
		return nil, err
	}
	return rtcBoundPacket{c, n.budget, n.inbound}, nil
}
func (n rtcBoundNet) DialTCP(ctx context.Context, l netip.Addr, r netip.AddrPort) (net.Conn, error) {
	c, err := n.Net.DialTCP(ctx, l, r)
	return n.wrap(c, err)
}
func (n rtcBoundNet) DialTLS(ctx context.Context, r netip.AddrPort, s string) (net.Conn, error) {
	c, err := n.Net.DialTLS(ctx, r, s)
	return n.wrap(c, err)
}

// Preserve optional capability detection: claiming hostname proxy support
// for a Net without it would suppress the ICE agent's normal dial path.
type rtcBoundProxyNet struct {
	rtcBoundNet
	dialer rtc.ProxyHostDialer
}

func boundRTCNet(n rtc.Net, out, in *rtcTraffic) rtc.Net {
	base := rtcBoundNet{n, out, in}
	if d, ok := n.(rtc.ProxyHostDialer); ok {
		return rtcBoundProxyNet{base, d}
	}
	return base
}
func (n rtcBoundProxyNet) DialProxiedHost(ctx context.Context, h string, p uint16, tls bool) (net.Conn, error) {
	c, err := n.dialer.DialProxiedHost(ctx, h, p, tls)
	return n.wrap(c, err)
}
func (n rtcBoundNet) wrap(c net.Conn, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	return rtcBoundStream{c, n.budget, n.inbound}, nil
}

type rtcBoundPacket struct {
	rtc.PacketConn
	budget  *rtcTraffic
	inbound *rtcTraffic
}

func (c rtcBoundPacket) WriteTo(p []byte, a netip.AddrPort) (int, error) {
	if !c.budget.take(len(p)) {
		return len(p), nil
	}
	return c.PacketConn.WriteTo(p, a)
}

type rtcBoundStream struct {
	net.Conn
	budget  *rtcTraffic
	inbound *rtcTraffic
}

func (c rtcBoundStream) Write(p []byte) (int, error) {
	if !c.budget.take(len(p)) {
		return 0, rtc.ErrBudget
	}
	return c.Conn.Write(p)
}

func (c rtcBoundPacket) ReadFrom(p []byte) (int, netip.AddrPort, error) {
	for {
		n, a, err := c.PacketConn.ReadFrom(p)
		if err != nil || c.inbound.take(n) {
			return n, a, err
		}
		// Socket readers are outside the mux/service worker. Pace discards so
		// a flooding source cannot make a rejected socket spin at wire speed.
		time.Sleep(10 * time.Millisecond)
	}
}
func (c rtcBoundStream) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && !c.inbound.take(n) {
		return 0, rtc.ErrBudget
	}
	return n, err
}
