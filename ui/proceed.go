package ui

// The browser's confirmation for going past an interstitial a tab
// process shows (tabproc/host/interstitial.go): the tab draws the warning
// itself, so the browser asks again in its own prompt, naming the site,
// before it allows it over http or past the blocker.

import (
	"strings"
	"time"

	"browser/engine"
	"browser/internal/i18n"
	"browser/tabproc/broker"
	"browser/tabproc/host"
)

// proceedArmDelay: OK of the confirmation does nothing for this long
// after it shows (a click or Enter meant for the page).
const proceedArmDelay = 700 * time.Millisecond

// Dialog kinds of the confirmation; never from a page (the tab's dialog
// kinds are checked when decoded: tabproc/proto validDialogKind).
const (
	proceedHTTP     = "proceed-http"
	proceedBlocked  = "proceed-blocked"
	proceedPhishing = "proceed-phishing"
	proceedMalware  = "proceed-malware"
)

func isProceedKind(k string) bool { return strings.HasPrefix(k, "proceed-") }

// proceedDialog sets the confirmation's text; the request's Message is
// the site's host.
func proceedDialog(d *dialogState) {
	site := cleanDialogText(d.req.Message, false)
	switch d.req.Kind {
	case proceedHTTP:
		d.title = i18n.T("proceed.http_title", "Continue to an insecure site?")
		d.req.Message = i18n.T("proceed.http_message", "{site} does not support a secure connection. HTTPS-Only mode will stop protecting this site; others on the network could see or change what you send and receive.", "site", site)
	case proceedPhishing, proceedMalware:
		d.title = i18n.T("proceed.threat_title", "Open a dangerous site?")
		d.req.Message = i18n.T("proceed.threat_message", "{site} is on a list of deceptive or harmful sites. It may try to steal your information or install malicious software.", "site", site)
	default:
		d.title = i18n.T("proceed.blocked_title", "Open a blocked page?")
		d.req.Message = i18n.T("proceed.blocked_message", "A filter list blocks pages from {site}. Opening it allows them for this session.", "site", site)
	}
	d.okText = i18n.T("proceed.continue", "Continue")
	d.req.OfferSuppress = false
}

// confirmProceed is the tab's host.Options.ConfirmProceed: the browser's
// prompt, in the tab's window, until answered or the tab goes away.
func (p *remotePage) confirmProceed(pr host.ProceedPrompt) bool {
	if p.cfg.OnJSDialog == nil || pr.URL == nil {
		return false
	}
	kind := proceedBlocked
	switch {
	case pr.Kind == broker.FailHTTPSOnly:
		kind = proceedHTTP
	case pr.Threat == "phishing":
		kind = proceedPhishing
	case pr.Threat == "malware":
		kind = proceedMalware
	}
	done, answered := make(chan struct{}), make(chan struct{})
	defer close(answered)
	go func() {
		defer close(done)
		select {
		case <-pr.Done:
		case <-p.closedCh():
		case <-answered:
		}
	}()
	r := p.cfg.OnJSDialog(engine.DialogRequest{Kind: kind, Message: pr.URL.Hostname(), Closed: done})
	return r.OK && !r.Abort
}
