package broker

import (
	"browser/netload"
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

func TestWebSocketAuthority(t *testing.T) {
	docs := NewDocs()
	topURL, _ := url.Parse("https://example.test/a")
	frameURL, _ := url.Parse("https://other.test/b")
	top, _ := docs.add(Doc{URL: topURL, Origin: "https://example.test"})
	frame, _ := docs.add(Doc{Parent: top, URL: frameURL, Origin: "https://other.test"})
	n := NewNet(docs, nil)
	q, err := n.WebSocketRequest(frame, "wss://socket.test/", []string{"echo"})
	if err != nil {
		t.Fatal(err)
	}
	if q.Origin != "https://other.test" || q.Initiator.String() != frameURL.String() || q.TopLevel.String() != topURL.String() || netload.CookiePartitionKey(q.SiteForCookies) != "" {
		t.Fatalf("authority %+v", q)
	}
	for _, target := range []string{"file:///secret", "ws://user:pass@socket.test/", "ws://socket.test/#frag"} {
		if _, err = n.WebSocketRequest(frame, target, nil); err == nil {
			t.Fatal("accepted", target)
		}
	}
	if _, err = n.WebSocketRequest(frame, "ws://socket.test/", []string{"a", "a"}); err == nil {
		t.Fatal("duplicate protocol")
	}
	ctx, cancel := n.WatchDocument(context.Background(), frame)
	defer cancel()
	n.RevokeFrame(frame)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("watch missed removal")
	}
	if _, err = n.WebSocketRequest(frame, "ws://socket.test/", nil); err == nil {
		t.Fatal("revoked authority")
	}
}
func TestWebSocketCount(t *testing.T) {
	n := NewNet(nil, nil)
	var release []func()
	for range 64 {
		f, ok := n.AcquireWebSocket()
		if !ok {
			t.Fatal("early limit")
		}
		release = append(release, f)
	}
	if _, ok := n.AcquireWebSocket(); ok {
		t.Fatal("missing limit")
	}
	release[0]()
	release[0]()
	f, ok := n.AcquireWebSocket()
	if !ok {
		t.Fatal("slot not released")
	}
	f()
	for _, f := range release {
		f()
	}
}

// An opaque https document (CSP sandbox) keeps its secure context for
// mixed content and sends no cookies.
func TestWebSocketOpaqueDocument(t *testing.T) {
	docs := NewDocs()
	u, _ := url.Parse("https://bank.test/sandboxed")
	d, _ := docs.add(Doc{URL: u, Sandbox: true})
	n := NewNet(docs, nil)
	q, err := n.WebSocketRequest(d, "wss://bank.test/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !q.OmitCredentials || q.Origin != "" || q.Initiator.String() != u.String() || q.TopLevel.String() != u.String() {
		t.Fatalf("opaque request %+v", q)
	}
	l := netload.NewLoader()
	if _, err := l.DialWebSocket(context.Background(), netload.WebSocketRequest{URL: mustURL("ws://public.test/"), Initiator: q.Initiator, TopLevel: q.TopLevel, InitiatorAddressSpace: q.InitiatorAddressSpace}); !errors.Is(err, netload.ErrMixedContent) {
		t.Fatalf("ws: from an opaque https document: %v", err)
	}
}
