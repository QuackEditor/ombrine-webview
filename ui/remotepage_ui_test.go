package ui

import (
	"runtime"
	"testing"
	"time"

	"browser/engine"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// The UI starts a tab a page opened with NavigateNewTab: it takes the
// recorded opener (and navigates with it).
func TestRemoteNewTabTakesOpener(t *testing.T) {
	u, initiator := "https://target.example/", "https://opener.example/"
	putOpener(u, initiator, openerRef{opener: host.OpenerFromURL(initiator)})
	defer takeOpener(u, initiator)
	p := &remotePage{}
	p.NavigateNewTab(engine.NewTabRequest{URL: u, Initiator: initiator})
	openers.Lock()
	_, remains := openers.m[[2]string{u, initiator}]
	openers.Unlock()
	if remains {
		t.Fatal("NavigateNewTab did not take its opener")
	}
}

// An answered dialog leaves no goroutine behind.
func TestRemoteDialogsReleaseWaiters(t *testing.T) {
	p := &remotePage{cfg: engine.Config{OnJSDialog: func(engine.DialogRequest) engine.DialogResult { return engine.DialogResult{OK: true} }}}
	defer p.Close()
	before := runtime.NumGoroutine()
	canceled := make(chan struct{}) // stays open after a normal reply
	for range 64 {
		p.onDialog(proto.Dialog{Kind: "alert"}, canceled)
	}
	time.Sleep(100 * time.Millisecond)
	if n := runtime.NumGoroutine() - before; n > 8 {
		t.Fatalf("answered dialogs kept %d goroutines", n)
	}
}
