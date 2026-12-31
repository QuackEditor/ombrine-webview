package broker

import (
	"context"
	"errors"
	"net/url"
	"time"

	"browser/netload"
)

// A failed top-level navigation shows one of the engine's interstitials
// in the tab: HTTPS-Only ("Continue to HTTP site"), a $document block or
// a threat list warning ("Proceed anyway"). Going past one changes the
// browser's state (a site allowed over http, a blocker exception), so the
// browser does it, and only for the failure it recorded itself here:
// the newest top-level navigation, while no newer one started, once,
// within failureTTL.

// failureTTL bounds how long an interstitial's proceed stays possible.
const failureTTL = 30 * time.Minute

// Failure kinds.
const (
	FailHTTPSOnly = "httpsonly"
	// FailBlocked: the content blocker refused the navigation, by a
	// $document rule or a threat list entry (the browser tells which from
	// its own blocker when the user proceeds).
	FailBlocked = "blocked"
)

// Failure is a top-level navigation that failed with an interstitial.
type Failure struct {
	Kind string
	// URL: for HTTPS-Only the http URL that was upgraded, for a block the
	// URL the rule or entry matched (a redirect hop's).
	URL *url.URL
	// Req is the URL the navigation requested: the page the tab shows an
	// error page for (the address bar shows it, without a padlock).
	Req *url.URL
	// from is the document whose authority the navigation had (nil: the
	// browser's own): going past the interstitial navigates with it.
	from *Doc
	gen  uint64
	when time.Time
	// TLS: the navigation failed on a certificate or TLS error (the
	// address bar's "Not secure"); with no Kind of its own.
	TLS bool
}

// noteFailure records the error of top-level navigation gen.
func (n *Net) noteFailure(gen uint64, req *url.URL, from *Doc, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrSuperseded) || req == nil {
		return // nothing shown for it
	}
	f := Failure{gen: gen, when: time.Now(), TLS: netload.IsTLSError(err), Req: copyURL(req), from: from}
	var he *netload.HTTPSOnlyError
	var be *netload.BlockedError
	switch {
	case errors.As(err, &he) && he.URL != nil:
		f.Kind, f.URL = FailHTTPSOnly, copyURL(he.URL)
	case errors.As(err, &be) && be.URL != nil:
		f.Kind, f.URL = FailBlocked, copyURL(be.URL)
	}
	n.mu.Lock()
	if gen == n.navGen {
		n.failure = f
	}
	n.mu.Unlock()
}

// TakeFailure reports whether the tab's newest top-level navigation
// failed with an interstitial of kind for u, no newer one started and the
// record was not used yet; it then uses it up. target is the URL that
// navigation requested and from the document whose authority it had
// (nil: the browser's own), to navigate again with.
func (n *Net) TakeFailure(kind string, u *url.URL) (target *url.URL, from *Doc, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f := n.failure
	if f.Kind == "" || f.Kind != kind || u == nil || f.URL == nil || f.URL.String() != u.String() ||
		f.Req == nil || f.gen != n.navGen || time.Since(f.when) > failureTTL {
		return nil, nil, false
	}
	n.failure.Kind = "" // used up; the error page stays shown
	return copyURL(f.Req), f.from, true
}

// LastFailure is the failure of the newest top-level navigation, if it
// is still the newest (the zero Failure otherwise).
func (n *Net) LastFailure() Failure {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.failure.Req == nil || n.failure.gen != n.navGen {
		return Failure{}
	}
	return n.failure
}
