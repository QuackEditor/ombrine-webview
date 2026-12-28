package tab

// What the page asks of the browser's UI (proto/pageui.go): dialogs,
// new tabs and downloads go to the browser, which checks them against
// its own records.

import (
	"context"
	"errors"

	"browser/download"
	"browser/engine"
	"browser/netload"
	"browser/tabproc/proto"
)

// dialog shows a page's dialog in the browser and waits for the answer
// (on the page's loop, as in the browser process).
func (t *tab) dialog(r engine.DialogRequest) engine.DialogResult {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-r.Closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	m, err := t.mux.Call(ctx, proto.KDialog, proto.EncodeDialog(proto.Dialog{Kind: r.Kind, Message: r.Message, Default: r.Default,
		Origin: r.Origin, Reload: r.Reload, OfferSuppress: r.OfferSuppress}))
	if err != nil {
		return engine.DialogResult{Abort: true}
	}
	d, err := proto.DecodeDialogResult(m.Payload)
	if err != nil {
		return engine.DialogResult{Abort: true}
	}
	return engine.DialogResult{OK: d.OK, Value: d.Value, Suppress: d.Suppress, Abort: d.Abort}
}

// openTab asks the browser for a new tab. A window.open opener does
// not cross processes: the new tab has none (as with noopener).
func (t *tab) openTab(r engine.NewTabRequest) {
	r.Popup.Discard()
	t.mux.Notify(proto.KOpenTab, proto.EncodeOpenTab(proto.OpenTab{URL: r.URL, Initiator: r.Initiator, ReferrerPolicy: r.ReferrerPolicy,
		Sandboxed: r.Sandbox.On, SandboxAllow: r.Sandbox.Allow}))
}

var errBlobDownload = errors.New("downloads of blob: URLs are not supported in a tab process yet")

// download hands a download to the browser, which fetches it again
// itself; what the tab already has of the response is dropped.
func (t *tab) download(req download.Request, resp *netload.Response, st *netload.Stream, abort func()) error {
	if st != nil {
		st.Close()
	}
	if abort != nil {
		abort()
	}
	u := req.URL
	if u == nil && resp != nil {
		u = resp.URL
	}
	if u == nil {
		return errors.New("download: no URL")
	}
	if u.Scheme == "blob" {
		return errBlobDownload
	}
	if len(u.String()) > 16<<10 {
		return errors.New("download: URL too long for a tab process") // a large data: URL
	}
	if len(req.Body) > proto.MaxDownloadBody {
		return errors.New("download: request body too large")
	}
	d := proto.Download{URL: u.String(), Method: req.Method, Body: req.Body, ContentType: req.ContentType, Suggested: req.Suggested,
		ReferrerPolicy: req.ReferrerPolicy, NoReferrer: req.NoReferrer, Frame: req.Frame}
	if req.Initiator != nil {
		d.Initiator = req.Initiator.String()
	}
	return t.mux.Notify(proto.KDownload, proto.EncodeDownload(d))
}
