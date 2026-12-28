package ui

// What a page in a tab process asks of the UI (tabproc/host pageui.go
// has checked it first): dialogs, new tabs, downloads.

import (
	"sync"
	"time"

	"browser/download"
	"browser/engine"
	"browser/netload"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

func (p *remotePage) onDialog(d proto.Dialog, closed <-chan struct{}) proto.DialogResult {
	if p.cfg.OnJSDialog == nil {
		return proto.DialogResult{}
	}
	// Also dismissed when this page closes or its tab process ends;
	// the waiter ends with the dialog.
	done, answered := make(chan struct{}), make(chan struct{})
	defer close(answered)
	t := p.current()
	go func() {
		defer close(done)
		select {
		case <-closed:
		case <-p.closedCh():
		case <-tabDone(t):
		case <-answered:
		}
	}()
	r := p.cfg.OnJSDialog(engine.DialogRequest{Kind: d.Kind, Message: d.Message, Default: d.Default, Reload: d.Reload,
		Origin: d.Origin, OfferSuppress: d.OfferSuppress, Closed: done})
	return proto.DialogResult{OK: r.OK, Value: r.Value, Suppress: r.Suppress, Abort: r.Abort}
}

func tabDone(t *host.Tab) <-chan struct{} {
	if t == nil {
		return nil
	}
	return t.Done()
}

func (p *remotePage) closedCh() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing == nil {
		p.closing = make(chan struct{})
		if p.closed {
			close(p.closing)
		}
	}
	return p.closing
}

func (p *remotePage) onOpenTab(r host.OpenTab) {
	if p.cfg.OnNewTab == nil {
		return
	}
	putOpener(r.URL, r.From.URL(), openerRef{opener: r.From, refPolicy: r.ReferrerPolicy})
	p.cfg.OnNewTab(engine.NewTabRequest{URL: r.URL, Initiator: r.From.URL(), ReferrerPolicy: r.ReferrerPolicy,
		Sandbox: engine.Sandbox{On: r.Sandboxed, Allow: r.SandboxAllow}})
}

func (p *remotePage) onDownload(d host.Download) {
	dm := p.cfg.Downloads
	if dm == nil {
		return
	}
	u, err := netload.ParseURL(d.URL)
	if err != nil || u == nil {
		return
	}
	dm.Start(download.Request{URL: u, Method: d.Method, Body: d.Body, ContentType: d.ContentType,
		Initiator: d.Initiator, TopLevel: d.TopLevel, InitiatorOrigin: d.Origin, Frame: d.Frame,
		ReferrerPolicy: d.ReferrerPolicy, NoReferrer: d.NoReferrer, Suggested: d.Suggested,
		Tab: p, Activation: d.Activation, Loader: p.cfg.Loader})
}

// openerRef is the authority a new tab's first navigation goes with.
type openerRef struct {
	opener    host.Opener
	refPolicy string
}

// The openers of new tabs a tab process asked for, from onOpenTab until
// the new tab's NavigateFrom takes them (the UI passes only URLs on).
var openers struct {
	sync.Mutex
	m map[[2]string]openerEntry
}

type openerEntry struct {
	ref openerRef
	at  time.Time
}

func putOpener(u, initiator string, r openerRef) {
	openers.Lock()
	defer openers.Unlock()
	if openers.m == nil {
		openers.m = map[[2]string]openerEntry{}
	}
	for k, e := range openers.m {
		if time.Since(e.at) > time.Minute {
			delete(openers.m, k)
		}
	}
	if len(openers.m) < 64 {
		openers.m[[2]string{u, initiator}] = openerEntry{r, time.Now()}
	}
}

// takeOpener returns the opener recorded for a new tab's navigation,
// else one from the initiator URL alone: from a page of this process,
// whose initiator the engine set.
func takeOpener(u, initiator string) openerRef {
	openers.Lock()
	e, ok := openers.m[[2]string{u, initiator}]
	if ok {
		delete(openers.m, [2]string{u, initiator})
	}
	openers.Unlock()
	if ok {
		return e.ref
	}
	return openerRef{opener: host.OpenerFromURL(initiator)}
}
