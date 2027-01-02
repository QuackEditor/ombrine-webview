package netload

import (
	"context"
	"errors"
	"testing"
)

func TestInlinePreviewLoader(t *testing.T) {
	l := &Loader{InlineOnly: true}
	ctx := context.Background()
	for _, raw := range []string{"https://example.invalid/", "file:///not-a-preview-resource"} {
		u, err := ParseURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		req := Request{URL: u}
		if _, err := l.Fetch(ctx, req); !errors.Is(err, ErrInlineOnly) {
			t.Fatal(raw, err)
		}
		if _, _, err := l.FetchStream(ctx, req); !errors.Is(err, ErrInlineOnly) {
			t.Fatal(raw, err)
		}
		if err := l.Preconnect(ctx, req); !errors.Is(err, ErrInlineOnly) {
			t.Fatal(err)
		}
		if err := l.PrefetchDNS(ctx, req); !errors.Is(err, ErrInlineOnly) {
			t.Fatal(err)
		}
	}
	if _, err := l.DialWebSocket(ctx, WebSocketRequest{}); !errors.Is(err, ErrInlineOnly) {
		t.Fatal(err)
	}
	u, err := ParseURL("data:text/plain,inline")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.Fetch(ctx, Request{URL: u}); err != nil {
		t.Fatal(err)
	}
}
