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
// within failureTTL, after the user confirmed it in the browser's own
// prompt (the tab's interstitial is drawn by the tab: tabproc/host
// interstitial.go).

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
	// Browser: the browser started the navigation itself (the address
	// bar, a bookmark, a restore: a token with no document's authority).
	// Only then does the address bar show Req: a navigation a page
	// started may fail behind the page it keeps drawing.
	Browser bool
	gen     uint64
	// When the failure was recorded: a proceed needs user input after it.
	When time.Time
	// TLS: the navigation failed on a certificate or TLS error (the
	// address bar's "Not secure"); with no Kind of its own.
	TLS bool
}

// noteFailure records the error of top-level navigation gen.
func (n *Net) noteFailure(gen uint64, req *url.URL, from *Doc, browser bool, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrSuperseded) || req == nil {
		return // nothing shown for it
	}
	f := Failure{gen: gen, When: time.Now(), TLS: netload.IsTLSError(err), Req: copyURL(req), from: from, Browser: browser}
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

// PeekFailure reports whether the tab's newest top-level navigation
// failed with an interstitial of kind for u, no newer one started and the
// record was not used yet (TakeFailure then uses it).
func (n *Net) PeekFailure(kind string, u *url.URL) (Failure, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.failureFor(kind, u) {
		return Failure{}, false
	}
	return n.failure, true
}

func (n *Net) failureFor(kind string, u *url.URL) bool {
	f := n.failure
	return f.Kind != "" && f.Kind == kind && u != nil && f.URL != nil && f.URL.String() == u.String() &&
		f.Req != nil && f.gen == n.navGen && time.Since(f.When) <= failureTTL
}

// TakeFailure uses up the record PeekFailure returned as f, if it is
// still the one (no newer navigation since): target is the URL that
// navigation requested and from the document whose authority it had
// (nil: the browser's own), to navigate again with.
func (n *Net) TakeFailure(f Failure) (target *url.URL, from *Doc, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.failureFor(f.Kind, f.URL) || n.failure.gen != f.gen || !n.failure.When.Equal(f.When) {
		return nil, nil, false
	}
	n.failure.Kind = "" // used up; the error page stays shown
	return copyURL(n.failure.Req), n.failure.from, true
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
