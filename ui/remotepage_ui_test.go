package ui

import (
	"runtime"
	"testing"
	"time"

	"browser/engine"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// A new tab's first navigation goes with the opener the request
// carries (an opaque one stays opaque whatever its URL); only a request
// without one, from an engine page of this process, uses its initiator.
func TestRemoteNewTabOpener(t *testing.T) {
	opaque := host.OpenerFromURL("")
	r := engine.NewTabRequest{URL: "https://example.test/", Initiator: "https://example.test/opaque", Opener: &openerRef{opener: opaque}}
	if o := openerOf(r); !o.opener.Opaque() {
		t.Fatal("an opaque opener lost its opacity")
	}
	r.Opener = nil
	if o := openerOf(r); o.opener.Opaque() || o.opener.URL() != r.Initiator {
		t.Fatalf("in-process opener %+v", o)
	}
	p := &remotePage{}
	p.NavigateNewTab(r) // no tab process: nothing to do, no panic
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
