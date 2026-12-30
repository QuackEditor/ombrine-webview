package tab

import (
	"context"
	"net/url"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

var _ netload.RemoteCookies = (*remote)(nil)

// DocumentCookie is document.cookie (netload.RemoteCookies): the
// browser keeps the jar and answers for the document the context names.
func (n *remote) DocumentCookie(ctx context.Context, docURL *url.URL) string {
	p := n.cookieMsg(ctx, docURL, "")
	if p == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	m, err := n.t.mux.Call(ctx, proto.KCookieGet, p)
	if err != nil {
		return ""
	}
	s, err := proto.DecodeCookieReply(m.Payload)
	if err != nil {
		return ""
	}
	return s
}

// SetDocumentCookie stores a document.cookie assignment in the browser;
// it returns once stored, so that a read right after sees it.
func (n *remote) SetDocumentCookie(ctx context.Context, docURL *url.URL, line string) {
	if line == "" || len(line) > proto.MaxCookieLine {
		return // the jar would refuse it (empty: not a cookie)
	}
	p := n.cookieMsg(ctx, docURL, line)
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	n.t.mux.Call(ctx, proto.KCookieSet, p)
}

func (n *remote) cookieMsg(ctx context.Context, docURL *url.URL, line string) []byte {
	id := netload.ClientFrom(ctx)
	if id == 0 || docURL == nil {
		return nil // no record in the browser (a local document): no cookies
	}
	return proto.DocCookie{Doc: id, URL: cookiePathURL(docURL), Line: line}.Encode()
}

// cookiePathURL is what the browser needs of the document's URL: its
// origin and path (cookie matching reads nothing else). A path too long
// for the message sends none: the browser then uses its record's URL
// (a long pushState URL must not turn document.cookie off).
func cookiePathURL(u *url.URL) string {
	s := (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
	if len(s) > proto.MaxCookieURL {
		return ""
	}
	return s
}
