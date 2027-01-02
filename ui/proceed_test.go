package ui

import (
	"net/url"
	"testing"
	"time"

	"browser/engine"
	"browser/tabproc/host"
)

// A change of security state alone reaches the UI: a reload of the same
// URL that fails on its certificate must drop the padlock.
func TestRemoteSecurityChangeSameURL(t *testing.T) {
	var got []engine.PageSecurity
	p := &remotePage{cfg: engine.Config{OnSecurity: func(_ string, s engine.PageSecurity) { got = append(got, s) }}}
	p.showAddress("https://bank.example/", "https://bank.example/", true)
	p.showAddress("https://bank.example/", "https://bank.example/", false)
	if len(got) != 1 {
		t.Fatalf("unchanged state sent again: %+v", got)
	}
	p.mu.Lock()
	p.shownSec = engine.PageSecurity{ErrorPage: true, CertError: true} // as for a failed reload
	p.mu.Unlock()
	p.showAddress("https://bank.example/", "https://bank.example/", false)
	if len(got) != 2 || got[1] != (engine.PageSecurity{}) {
		t.Fatalf("security change not sent: %+v", got)
	}
}

// The browser's confirmation: its own kind and text, never the page's;
// ended when the tab goes away.
func TestRemoteConfirmProceed(t *testing.T) {
	var req engine.DialogRequest
	answer := engine.DialogResult{OK: true}
	p := &remotePage{cfg: engine.Config{OnJSDialog: func(r engine.DialogRequest) engine.DialogResult {
		req = r
		return answer
	}}}
	defer p.Close()
	u, _ := url.Parse("http://plain.example/x")
	done := make(chan struct{})
	if !p.confirmProceed(host.ProceedPrompt{Kind: "httpsonly", URL: u, Done: done}) || req.Kind != proceedHTTP || req.Message != "plain.example" {
		t.Fatalf("request %+v", req)
	}
	p.confirmProceed(host.ProceedPrompt{Kind: "blocked", Threat: "malware", URL: u, Done: done})
	if req.Kind != proceedMalware {
		t.Fatalf("kind %q", req.Kind)
	}
	answer = engine.DialogResult{OK: true, Abort: true}
	if p.confirmProceed(host.ProceedPrompt{Kind: "blocked", URL: u, Done: done}) {
		t.Fatal("an aborted prompt confirmed")
	}
	d := &dialogState{req: engine.DialogRequest{Kind: proceedHTTP, Message: "plain.example"}}
	proceedDialog(d)
	if d.title == "" || d.okText == "" || d.req.OfferSuppress {
		t.Fatalf("dialog %+v", d)
	}
	// the OK button does nothing at first
	b := &Browser{}
	tb := &tab{}
	tb.dialog = d
	d.reply = make(chan engine.DialogResult, 1)
	d.notBefore = time.Now().Add(time.Hour)
	b.acceptDialog(tb)
	if tb.dialog == nil {
		t.Fatal("answered before the delay")
	}
}

// A page's dialog waits behind the browser's confirmation; it never
// replaces or aborts it.
func TestProceedDialogNotDisplaced(t *testing.T) {
	h := startUI(t, "about:blank")
	h.call(func() {
		tb := h.b.cur()
		var got []engine.DialogResult
		pd := &dialogState{req: engine.DialogRequest{Kind: proceedHTTP, Message: "plain.example"}, reply: make(chan engine.DialogResult, 1)}
		pd.onAnswer = func(r engine.DialogResult) { got = append(got, r) }
		proceedDialog(pd)
		js := &dialogState{req: engine.DialogRequest{Kind: "confirm"}, reply: make(chan engine.DialogResult, 1)}
		h.b.showDialog(tb, pd)
		h.b.showDialog(tb, js)
		if tb.dialog != pd || pd.next != js || len(got) != 0 {
			t.Fatalf("page dialog displaced the confirmation: %p, %v", tb.dialog, got)
		}
		if pd.curFocus() != "cancel" {
			t.Fatalf("focus %q", pd.curFocus())
		}
		h.b.acceptDialog(tb) // too early: ignored
		if tb.dialog != pd {
			t.Fatal("answered within the arming delay")
		}
		h.b.cancelDialog(tb)
		if len(got) != 1 || got[0].OK || tb.dialog != js {
			t.Fatalf("after cancel: %v %p", got, tb.dialog)
		}
	})
}
