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

// RemoteCookies is implemented by a RemoteNet whose owner keeps the
// cookie jar (a sandboxed tab: the browser holds the profile's
// cookies). document.cookie then goes to it for the document the
// context names (WithClient) at its current URL; the owner scopes it
// from its own record of that document, never from the caller's word.
type RemoteCookies interface {
	DocumentCookie(ctx context.Context, docURL *url.URL) string
	SetDocumentCookie(ctx context.Context, docURL *url.URL, line string)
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
	case "http", "https", "file", "app", "blob":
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

// RecomputeType applies the loader's header and body MIME rules to a response
// received over a process boundary. Callers must supply a bounded body prefix.
func (r *Response) RecomputeType() { r.finishType() }
