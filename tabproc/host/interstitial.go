package host

import (
	"errors"
	"net/url"
	"time"

	"browser/contentblock"
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// A tab process has no content blocker and no profile: its engine draws
// the block page, the threat warning and HTTPS-Only's interstitial from
// what the browser puts in the error (describeBlock), and asks the
// browser to go past one (KProceed). The browser considers it only for
// the failure the broker recorded (the tab's newest top-level
// navigation, once) and the user's click or key press in the tab after
// it, then asks the user in its own prompt; if confirmed, it changes its
// own state (a blocker exception for the session, or the site allowed
// over http in the profile) and navigates again.

// blocker is the browser's content blocker for the tab's requests.
func (t *Tab) blocker() *contentblock.Service {
	s, _ := t.o.Loader.Blocker.(*contentblock.Service)
	return s
}

// describeBlock adds to a blocked navigation's error what the tab's
// block page shows: the list that matched, or the threat list entry.
func (t *Tab) describeBlock(err error) error {
	var be *netload.BlockedError
	svc := t.blocker()
	if !errors.As(err, &be) || be.URL == nil || svc == nil {
		return err
	}
	d := *be
	if m, ok := svc.ThreatWarning(be.URL); ok {
		d.ThreatCategory = "phishing"
		if m.Category == contentblock.ThreatMalware {
			d.ThreatCategory = "malware"
		}
		d.ThreatList, d.ThreatURL = m.List, m.URL
	} else {
		d.List = svc.DocumentList(be.URL)
	}
	return &d
}

// interstitialDelay is the engine's (navui.go interstitialInputDelay):
// input in the first moments after the failure does not count, so a
// click meant for the page before it cannot go past the warning.
const interstitialDelay = 500 * time.Millisecond

// ProceedPrompt asks the user, in the browser's own UI, to confirm going
// past an interstitial the tab shows (the tab draws its own; a
// compromised tab could draw anything there).
type ProceedPrompt struct {
	Kind   string   // broker.FailHTTPSOnly or broker.FailBlocked
	URL    *url.URL // the URL allowed: the http URL, or the blocked one
	Threat string   // for a block: "phishing", "malware", "" (a filter list)
	// Done is closed when the tab goes away: the prompt must end then.
	Done <-chan struct{}
}

// proceed answers the tab's KProceed: denied, or accepted, the browser
// then asking the user in its own prompt (Options.ConfirmProceed); only
// if the user confirms does it record the choice and navigate again.
func (t *Tab) proceed(m wire.Msg, r wire.Responder) {
	if m.ID == 0 {
		t.fail(errors.New("host: proceed without a call"))
		return
	}
	p, err := proto.DecodeProceed(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad proceed"))
		return
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Host == "" || t.o.ConfirmProceed == nil {
		r.Error("denied")
		return
	}
	var svc *contentblock.Service
	switch p.Kind {
	case broker.FailHTTPSOnly:
		if t.o.AllowInsecureHTTP == nil || u.Scheme != "http" {
			r.Error("denied")
			return
		}
	case broker.FailBlocked:
		if svc = t.blocker(); svc == nil {
			r.Error("denied")
			return
		}
	default:
		r.Error("denied")
		return
	}
	// The browser's own failure record, then the user's input in the
	// tab after it (past the interstitial's delay), as the browser saw
	// them; one prompt at a time.
	f, ok := t.net.PeekFailure(p.Kind, u)
	if !ok || !t.consumeActivationAfter(f.When.Add(interstitialDelay)) || !t.proceeding.CompareAndSwap(false, true) {
		r.Error("denied")
		return
	}
	pr := ProceedPrompt{Kind: p.Kind, URL: copyURL(u), Done: t.Done()}
	if svc != nil {
		if m, threat := svc.ThreatWarning(u); threat {
			pr.Threat = "phishing"
			if m.Category == contentblock.ThreatMalware {
				pr.Threat = "malware"
			}
		}
	}
	r.Reply(proto.KProceed, nil)
	go func() {
		defer t.proceeding.Store(false)
		if !t.o.ConfirmProceed(pr) {
			return
		}
		target, from, ok := t.net.TakeFailure(f) // still the newest navigation's
		if !ok {
			return
		}
		switch p.Kind {
		case broker.FailHTTPSOnly:
			t.o.AllowInsecureHTTP(u)
		case broker.FailBlocked:
			// what the user was asked about: a threat entry, or a filter
			// list (a threat list updated meanwhile allows nothing)
			if _, threat := svc.ThreatWarning(u); threat != (pr.Threat != "") {
				return
			} else if threat {
				svc.AllowThreat(u) // that entry only
			} else {
				svc.AllowDocument(u.Hostname())
			}
		}
		// The browser navigates again, with the authority the failed
		// navigation had: its own, or the starting document's (a link,
		// a form: as a GET, as the engine replays these).
		if from != nil {
			t.NavigateFrom(target.String(), Opener{doc: *from}, "")
		} else {
			t.Navigate(target.String())
		}
	}()
}

func copyURL(u *url.URL) *url.URL {
	c := *u
	if u.User != nil {
		c.User = new(url.Userinfo)
		*c.User = *u.User
	}
	return &c
}

// Failed reports the URL of the tab's newest top-level navigation if the
// browser started it and it failed (the browser's record), and whether
// that was a TLS or certificate failure. A navigation a page started is
// left out: the page may keep drawing its own content behind it.
func (t *Tab) Failed() (u string, tls bool, ok bool) {
	f := t.net.LastFailure()
	if f.Req == nil || !f.Browser {
		return "", false, false
	}
	return f.Req.String(), f.TLS, true
}
