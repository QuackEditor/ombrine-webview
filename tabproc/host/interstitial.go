package host

import (
	"errors"
	"net/url"

	"browser/contentblock"
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// A tab process has no content blocker and no profile: its engine draws
// the block page, the threat warning and HTTPS-Only's interstitial from
// what the browser puts in the error (describeBlock), and asks the
// browser to go past one (KProceed). The browser lets it only for the
// failure the broker recorded (the tab's newest top-level navigation,
// once) and right after the user's click or key press in the tab, then
// changes its own state: a blocker exception for the session, or the
// site allowed over http in the profile. The tab then navigates as the
// page itself would.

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

// proceed answers the tab's KProceed.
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
	if err != nil || u.Host == "" {
		r.Error("denied")
		return
	}
	// The user's input, as the browser recorded it, then the failure
	// (used up only when everything else holds).
	if !t.consumeActivation() {
		r.Error("denied")
		return
	}
	var target *url.URL
	var from *broker.Doc
	ok := false
	switch p.Kind {
	case broker.FailHTTPSOnly:
		if t.o.AllowInsecureHTTP != nil && u.Scheme == "http" {
			if target, from, ok = t.net.TakeFailure(broker.FailHTTPSOnly, u); ok {
				t.o.AllowInsecureHTTP(u)
			}
		}
	case broker.FailBlocked:
		if svc := t.blocker(); svc != nil {
			if target, from, ok = t.net.TakeFailure(broker.FailBlocked, u); ok {
				if _, threat := svc.ThreatWarning(u); threat {
					svc.AllowThreat(u) // that entry only
				} else {
					svc.AllowDocument(u.Hostname())
				}
			}
		}
	}
	if !ok {
		r.Error("denied")
		return
	}
	r.Reply(proto.KProceed, nil)
	// The browser navigates again, with the authority the failed
	// navigation had: its own, or the starting document's (a link, a
	// form: as a GET, as the engine replays these).
	if from != nil {
		t.NavigateFrom(target.String(), Opener{doc: *from}, "")
	} else {
		t.Navigate(target.String())
	}
}

// Failed reports the URL of the tab's newest top-level navigation if it
// failed (the browser's record), and whether that was a TLS or
// certificate failure.
func (t *Tab) Failed() (u string, tls bool, ok bool) {
	f := t.net.LastFailure()
	if f.Req == nil {
		return "", false, false
	}
	return f.Req.String(), f.TLS, true
}
