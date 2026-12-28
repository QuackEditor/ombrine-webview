package ui

// What a page in a tab process asks of the UI (tabproc/host pageui.go
// has checked it first): dialogs, new tabs, downloads.

import (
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
	// Never a sandboxed popup: it would run in this process (host
	// refuses them already).
	if p.cfg.OnNewTab == nil || r.Sandboxed {
		return
	}
	// The opener goes with the request; an in-process (sandboxed) popup
	// gets its initiator URL, about:blank for an opaque opener.
	initiator := r.From.URL()
	if r.From.Opaque() {
		initiator = "about:blank"
	}
	p.cfg.OnNewTab(engine.NewTabRequest{URL: r.URL, Initiator: initiator, ReferrerPolicy: r.ReferrerPolicy,
		Opener: &openerRef{opener: r.From, refPolicy: r.ReferrerPolicy}})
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

// openerOf returns the opener a new tab's request carries: the
// browser's record from the opening tab process (onOpenTab), else one
// from the initiator URL, which only an engine page of this process set
// (its NavigateNewTab and NavigateFrom).
func openerOf(r engine.NewTabRequest) openerRef {
	if o, ok := r.Opener.(*openerRef); ok && o != nil {
		return *o
	}
	return openerRef{opener: host.OpenerFromURL(r.Initiator), refPolicy: r.ReferrerPolicy}
}
