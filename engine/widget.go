package engine

import (
	"net/url"
	"strings"

	"browser/internal/origin"
	"browser/internal/widgetid"
)

// inWidget reports whether ds is a widget document (app://<id>,
// docs/widgets.md) or is nested in one: about:blank, srcdoc, blob: and
// sandboxed frames inside a widget keep its limits.
//
// app: is a secure context (netload.IsPotentiallyTrustworthy), so
// widgets get Web Crypto and the other secure-context APIs, but the
// powerful features below are refused to them whatever the user's
// settings: a widget never gets camera, microphone, screen capture,
// location, clipboard reading, notifications, passkeys or WebRTC
// (which would dial the network past the widget egress policy).
func (ds *docState) inWidget() bool {
	for d, i := ds, 0; d != nil; d, i = d.parent, i+1 {
		if i > maxPPDepth {
			return true // fail closed
		}
		if !d.org.IsOpaque() && d.org.Scheme() == widgetid.Scheme {
			return true
		}
	}
	return false
}

// appContext returns the URL of the app document that ds is, or is nested
// in (about:blank, srcdoc, blob: and sandboxed frames of an app), or nil
// outside apps. Navigation and new-tab checks use it instead of ds.url,
// so a nested document cannot leave the app's limits by navigating the
// top-level context or opening a tab. A nil ds has no app context.
func (ds *docState) appContext() *url.URL {
	for d, i := ds, 0; d != nil; d, i = d.parent, i+1 {
		if i > maxPPDepth {
			// fail closed: an app URL no target belongs to
			return &url.URL{Scheme: widgetid.Scheme, Host: "invalid"}
		}
		if d.url != nil && strings.EqualFold(d.url.Scheme, widgetid.Scheme) {
			return d.url
		}
		if !d.org.IsOpaque() && d.org.Scheme() == widgetid.Scheme {
			return &url.URL{Scheme: widgetid.Scheme, Host: d.org.Host(), Path: "/"}
		}
	}
	return nil
}

// navInitiator is the initiator URL navigation checks use for a
// navigation started by ds: its app context inside an app, else
// fallback.
func (ds *docState) navInitiator(fallback *url.URL) *url.URL {
	if a := ds.appContext(); a != nil {
		return a
	}
	return fallback
}

// offlineApp reports whether this is an installed offline app's own
// document. Use the profile loader's record, never a URL alone. Isolated
// tab processes lack the profile's acceleration preferences and stay on
// their existing policy until those settings can be propagated.
func (ds *docState) offlineApp() bool {
	if ds.p.cfg.Profile == nil || ds.org.IsOpaque() || ds.org.Scheme() != widgetid.Scheme {
		return false
	}
	top := ds.topDoc()
	if top.url == nil || top.url.Scheme != widgetid.Scheme || !top.org.SameOrigin(ds.org) || top.ipage != nil || top.viewSource || top.pdf != nil {
		return false
	}
	l := ds.p.cfg.Loader
	if l == nil || l.Widgets == nil {
		return false
	}
	info, ok := l.Widgets(ds.org.Serialize())
	return ok && !info.Online
}

// sameWidget reports whether initiator is a document of the widget u
// belongs to (both app://<id> of the same id, valid).
func sameWidget(initiator, u *url.URL) bool {
	a, b := origin.FromURL(initiator), origin.FromURL(u)
	return !a.IsOpaque() && a.Scheme() == widgetid.Scheme && a.SameOrigin(b)
}

// A document never survives an edit to the app it was loaded from.
// Generation-scoped tasks cannot replace a page the user navigated to.
func (ds *docState) watchWidget(ch <-chan struct{}) {
	ctx := ds.ctx
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			ds.post("navigation", func() {
				if ds.unloaded || ds.p.cur != ds {
					return
				}
				addr := "about:apps"
				if l := ds.p.cfg.Loader; l != nil && l.Widgets != nil {
					if _, ok := l.Widgets(ds.org.Serialize()); ok {
						addr = ds.org.Serialize() + "/"
					}
				}
				ds.p.navigate(navRequest{url: addr, userTyped: true})
			})
		}
	}()
}
