package ui

// What a page in a tab process asks of the UI (tabproc/host pageui.go
// has checked it first): dialogs, new tabs, downloads.

import (
	"browser/download"
	"browser/engine"
	"browser/netload"
	"browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
	"net/url"
	"time"
)

func (p *remotePage) onDialog(d proto.Dialog, closed <-chan struct{}) proto.DialogResult {
	p.mu.Lock()
	now := time.Now()
	keep := p.dialogRecent[:0]
	for _, at := range p.dialogRecent {
		if now.Sub(at) < time.Minute {
			keep = append(keep, at)
		}
	}
	p.dialogRecent = keep
	blocked := p.dialogSuppressed || len(keep) >= remoteAuthPerMinute
	if !blocked {
		p.dialogRecent = append(p.dialogRecent, now)
	}
	if !blocked {
		p.dialogCount++
	}
	d.OfferSuppress = p.dialogCount > 1 // the document's second dialog on
	p.mu.Unlock()
	if blocked || p.cfg.OnJSDialog == nil {
		return proto.DialogResult{OK: d.Kind == "beforeunload"}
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
	if r.Suppress || r.Abort {
		p.mu.Lock()
		p.dialogSuppressed = true
		p.mu.Unlock()
	}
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
	// The opener goes with the request; an opaque opener's initiator is
	// about:blank. A sandboxed popup gets its own tab process with the
	// flags it inherits (host.Options.Sandbox, the broker's Popup).
	initiator := r.From.URL()
	if r.From.Opaque() {
		initiator = "about:blank"
	}
	req := engine.NewTabRequest{URL: r.URL, Initiator: initiator, ReferrerPolicy: r.ReferrerPolicy,
		Opener: &openerRef{opener: r.From, refPolicy: r.ReferrerPolicy}}
	if r.Sandboxed {
		req.Sandbox = engine.Sandbox{On: true, Allow: r.SandboxAllow}
	}
	p.cfg.OnNewTab(req)
}

func (p *remotePage) onDownload(d host.Download) {
	dm := p.cfg.Downloads
	if dm == nil {
		if d.Stream != nil {
			d.Stream.Close()
		}
		if d.Abort != nil {
			d.Abort()
		}
		return
	}
	if req, ok := p.downloadRequest(d); ok {
		if d.Response != nil {
			dm.StartResponse(req, d.Response, d.Stream, d.Abort)
		} else {
			dm.Start(req)
		}
	} else {
		if d.Stream != nil {
			d.Stream.Close()
		}
		if d.Abort != nil {
			d.Abort()
		}
	}
}

func (p *remotePage) downloadRequest(d host.Download) (download.Request, bool) {
	u, err := netload.ParseURL(d.URL)
	if err != nil || u == nil {
		return download.Request{}, false
	}
	req := download.Request{URL: u, Method: d.Method, Body: d.Body, ContentType: d.ContentType,
		Initiator: d.Initiator, TopLevel: d.TopLevel, InitiatorOrigin: d.Origin, Frame: d.Frame,
		ReferrerPolicy: d.ReferrerPolicy, NoReferrer: d.NoReferrer, Suggested: d.Suggested,
		Tab: p, UserInitiated: d.UserInitiated, Activation: d.Activation, Loader: p.cfg.Loader, CrossSiteAncestor: d.CrossSiteAncestor}
	if p.cfg.Profile != nil {
		req.Permissions = p.cfg.Profile.PermissionPrefs()
	}
	return req, true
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

// upgradeHTTP is HTTPS-Only mode for the tab's top-level navigations
// (engine/httpsonly.go httpsOnlyHook), read from the profile on every
// request so a change in Settings applies at once.
func (p *remotePage) upgradeHTTP(u *url.URL) bool {
	prof := p.cfg.Profile
	if prof == nil {
		return false
	}
	ps := prof.Prefs()
	return ps.Get().HTTPSOnly && ps.HTTPSOnlyFor(u)
}

// allowInsecureHTTP remembers the user's "Continue to HTTP site" for the
// site of u (the host checked the request: tabproc/host/interstitial.go).
func (p *remotePage) allowInsecureHTTP(u *url.URL) {
	if prof := p.cfg.Profile; prof != nil {
		if site := profile.SiteKey(u); site != "" {
			_ = prof.Prefs().AllowInsecureHTTP(site)
		}
	}
}
