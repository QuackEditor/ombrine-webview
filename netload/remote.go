package netload

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
)

// RemoteNet delegates network authority to the process owning the profile.
type RemoteNet interface {
	Fetch(context.Context, *Request) (*Response, error)
	FetchStream(context.Context, *Request) (*Response, *Stream, error)
}

var ErrRemoteUnsupported = errors.New("netload: operation unavailable with remote networking")

type clientKey struct{}

func WithClient(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, clientKey{}, id)
}
func ClientFrom(ctx context.Context) uint64 { id, _ := ctx.Value(clientKey{}).(uint64); return id }

type replacesKey struct{}

// WithReplaces marks a frame navigation with the browser-side ID of the
// document the frame shows now, which the new one replaces (the browser
// then revokes it).
func WithReplaces(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, replacesKey{}, id)
}

// ReplacesFrom returns what WithReplaces stored, or 0.
func ReplacesFrom(ctx context.Context) uint64 { id, _ := ctx.Value(replacesKey{}).(uint64); return id }
func remoteURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "file":
		return true
	}
	return false
}

// NewRemoteStream applies the same bounded reads as a local body.
func NewRemoteStream(body io.ReadCloser, limit int64, cancel func()) *Stream {
	if limit <= 0 || limit > 1<<30 {
		limit = 1 << 30
	}
	if body == nil {
		body = io.NopCloser(strings.NewReader(""))
	}
	s := newStream(body, nil, limit)
	s.cancel = cancel
	return s
}
