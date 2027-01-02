//go:build quack

package netload

import (
	"context"
	"errors"
	"net/url"
	"testing"
)

func TestQuackOffline(t *testing.T) {
	// Any delegation to the browser broker would call a nil interface.
	l := &Loader{Remote: struct{ RemoteNet }{}}
	ctx := t.Context()
	for _, raw := range []string{"https://example.invalid/", "file:///tmp/test", "app://example/", "custom:entry"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		req := Request{URL: u}
		if _, err := l.Fetch(ctx, req); !errors.Is(err, ErrBlockedByClient) {
			t.Errorf("fetch %s: %v", raw, err)
		}
		if _, _, err := l.FetchStream(ctx, req); !errors.Is(err, ErrBlockedByClient) {
			t.Errorf("stream %s: %v", raw, err)
		}
	}
	l.RegisterScheme("blob", func(context.Context, *Request) (*Response, error) {
		return &Response{Status: 200}, nil
	})
	for _, raw := range []string{"data:text/plain,ok", "about:blank", "blob:null/1234"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := l.FetchStream(ctx, Request{URL: u}); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if err := l.Preconnect(ctx, Request{}); !errors.Is(err, ErrInlineOnly) {
		t.Errorf("preconnect: %v", err)
	}
	if err := l.PrefetchDNS(ctx, Request{}); !errors.Is(err, ErrInlineOnly) {
		t.Errorf("DNS: %v", err)
	}
	if _, err := l.DialWebSocket(ctx, WebSocketRequest{}); !errors.Is(err, ErrInlineOnly) {
		t.Errorf("WebSocket: %v", err)
	}
	if _, err := l.CatalogData(ctx, "https://example.invalid/", 1024); !errors.Is(err, ErrBlockedByClient) {
		t.Errorf("catalog: %v", err)
	}
}
