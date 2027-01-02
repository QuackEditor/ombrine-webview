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
	m, err := t.mux.Call(ctx, proto.KDialog, proto.EncodeDialog(proto.Dialog{Client: r.Client, Kind: r.Kind, Message: r.Message, Default: r.Default,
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
	t.mux.Notify(proto.KOpenTab, proto.EncodeOpenTab(proto.OpenTab{Client: r.Client, URL: r.URL, Initiator: r.Initiator, ReferrerPolicy: r.ReferrerPolicy,
		Sandboxed: r.Sandbox.On, SandboxAllow: r.Sandbox.Allow}))
}

// download transfers an existing response, or asks the browser to fetch a link.
func (t *tab) download(req download.Request, resp *netload.Response, st *netload.Stream, abort func()) error {
	if resp != nil && resp.Header.Get(proto.DownloadHandledHeader) == "1" {
		return nil
	}
	u := req.URL
	if u == nil && resp != nil {
		u = resp.URL
	}
	if u == nil {
		return errors.New("download: no URL")
	}
	d := proto.Download{URL: u.String(), Method: req.Method, ContentType: req.ContentType, Suggested: req.Suggested, ReferrerPolicy: req.ReferrerPolicy, NoReferrer: req.NoReferrer, Frame: req.Frame}
	if req.Initiator != nil {
		d.Initiator = req.Initiator.String()
	}
	if resp != nil && resp.ContentType == "application/pdf" && (u.Scheme == "http" || u.Scheme == "https") && !req.Frame {
		if st != nil {
			st.Close()
		}
		if abort != nil {
			abort()
		}
		return t.mux.Notify(proto.KSavePDF, nil)
	}
	if resp != nil {
		// Body is already in this response, including POST uploads claimed by the broker.
		d.Method, d.ContentType = "", ""
		if u.Scheme == "data" {
			d.URL = "data:application/octet-stream,"
		}
		copyResp := *resp
		copyResp.URL, _ = netload.ParseURL(d.URL)
		copyResp.URLList = nil
		id, err := t.keepDownload(&copyResp, st, abort)
		if err != nil {
			return err
		}
		d.Transfer = id
	} else {
		if len(req.Body) > proto.MaxDownloadBody {
			return errors.New("download: request body too large")
		}
		d.Body = req.Body
	}
	return t.mux.Notify(proto.KDownload, proto.EncodeDownload(d))
}
