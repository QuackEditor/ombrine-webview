package netload

import (
	"errors"
	"net/url"
	"strings"

	"browser/internal/origin"
	"browser/internal/widgetid"
)

// Widgets and games (docs/widgets.md, "What leaves a widget"). A widget
// document lives at app://<id>/. What it may load depends on its kind:
//
//   - offline: its own files, data: and its own blob: URLs; nothing
//     from the network, ever;
//   - online: the same, plus fetch/XHR, images, fonts and media (and
//     WebSockets) from the exact https:// and wss:// origins the user
//     approved; never scripts, styles, documents or frames from them.
//
// Neither kind navigates anywhere but inside itself. Web content can't
// load app: URLs at all, and gets the same error whether or not the
// widget exists. The check runs before any DNS lookup or connection, on
// every redirect hop and for WebSockets. With tab isolation the broker
// runs the same function on its own records.

// ErrWidgetBlocked is the error of a load the widget policy refuses. It
// never says whether a widget exists.
var ErrWidgetBlocked = errors.New("netload: blocked by the widget policy")

// WidgetInfo describes an installed widget for the policy.
type WidgetInfo struct {
	Invalidated <-chan struct{} // closed on change or deletion
	Online      bool
	Servers     []string // exact origins, https:// or wss://
}

// WidgetLookup returns an installed widget's kind and servers by its
// serialized origin (app://<id>); ok false for a widget that isn't
// installed, which then gets the offline rules.
type WidgetLookup func(origin string) (info WidgetInfo, ok bool)

// widgetOriginOf returns the serialized widget origin of u (app://<id>,
// or the widget a blob: URL belongs to), or "".
func widgetOriginOf(u *url.URL) string {
	if u == nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case widgetid.Scheme, "blob":
		o := origin.FromURL(u)
		if !o.IsOpaque() && o.Scheme() == widgetid.Scheme {
			return o.Serialize()
		}
	}
	return ""
}

// requestWidget returns the widget a request is made for: its
// initiator's, or its top-level document's (for about:blank, srcdoc and
// other documents nested in a widget, which keep its limits).
func requestWidget(initiator, topLevel *url.URL) string {
	if w := widgetOriginOf(initiator); w != "" {
		return w
	}
	return widgetOriginOf(topLevel)
}

// CheckWidget applies the same policy in the broker using the browser's
// record of the process's app, including for opaque child documents.
func (l *Loader) CheckWidget(app, target *url.URL, dest Destination) error {
	return l.checkWidget(app, app, target, dest, false)
}

// CheckWidgetWebSocket is CheckWidget for a WebSocket from the app to
// target (a ws or wss URL).
func (l *Loader) CheckWidgetWebSocket(app, target *url.URL) error {
	return l.checkWidget(app, app, target, DestEmpty, true)
}

// checkWidget applies the widget policy to a load of target (the first
// URL or a redirect target) with destination dest. ws marks a
// WebSocket.
func (l *Loader) checkWidget(initiator, topLevel, target *url.URL, dest Destination, ws bool) error {
	w := requestWidget(initiator, topLevel)
	ts := ""
	if target != nil {
		ts = strings.ToLower(target.Scheme)
	}
	if w == "" {
		// Web content (or anything that isn't a widget) never loads a
		// widget: same error for installed and missing widgets, decided
		// before any lookup. Browser-initiated navigations (no
		// initiator: the address bar, the new-tab page) may.
		if ts == widgetid.Scheme && (initiator != nil || !dest.isNavigation()) {
			return ErrWidgetBlocked
		}
		return nil
	}
	switch ts {
	case widgetid.Scheme:
		if widgetOriginOf(target) == w {
			return nil
		}
		return ErrWidgetBlocked // another widget
	case "blob":
		if widgetOriginOf(target) == w {
			return nil
		}
		return ErrWidgetBlocked
	case "data":
		if dest.isNavigation() {
			return ErrWidgetBlocked // a data: document would be a way out
		}
		return nil
	case "about":
		return nil // about:blank, about:srcdoc: no network
	case "https", "wss":
	default:
		return ErrWidgetBlocked // http, file, ftp, unknown schemes, mailto...
	}
	// The network: online widgets only, approved origins only, data and
	// media only.
	if dest.isNavigation() {
		return ErrWidgetBlocked
	}
	switch dest {
	case DestEmpty, DestImage, DestFont, DestMedia:
	default:
		return ErrWidgetBlocked // scripts, styles, objects: never remote code
	}
	if (ts == "wss") != ws {
		return ErrWidgetBlocked
	}
	var info WidgetInfo
	ok := false
	if l.Widgets != nil {
		info, ok = l.Widgets(w)
	}
	if !ok || !info.Online {
		return ErrWidgetBlocked
	}
	o := origin.FromURL(target)
	if o.IsOpaque() {
		return ErrWidgetBlocked
	}
	want := o.Serialize()
	for _, s := range info.Servers {
		if s == want {
			return nil
		}
	}
	return ErrWidgetBlocked
}
