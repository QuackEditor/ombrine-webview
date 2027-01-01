package proto

// Messages for what a page asks of the browser's UI: JavaScript
// dialogs, new tabs and downloads. All are claims of the tab: the
// browser checks them against its own records (tabproc/host).

import "browser/tabproc/wire"

const DownloadHandledHeader = "X-Ombrine-Download-Handled"

const (
	maxDialogText = 16 << 10 // as engine's maxDialogText
	maxShort      = 256
	// MaxDownloadBody bounds the request body of a download a tab hands
	// over (a form POST that became a download).
	MaxDownloadBody = 64 << 10
)

// Dialog is an alert, confirm, prompt or beforeunload dialog
// (engine.DialogRequest).
type Dialog struct {
	Client        uint64
	Kind          string // "alert", "confirm", "prompt", "beforeunload"
	Message       string
	Default       string
	Origin        string // the document's serialized origin (a claim)
	Reload        bool
	OfferSuppress bool
}

func validDialogKind(k string) bool {
	switch k {
	case "alert", "confirm", "prompt", "beforeunload":
		return true
	}
	return false
}

func EncodeDialog(d Dialog) []byte {
	var w wire.Writer
	w.U64(d.Client)
	w.Str(clip(d.Kind, maxShort))
	w.Str(clip(d.Message, maxDialogText))
	w.Str(clip(d.Default, maxDialogText))
	w.Str(clip(d.Origin, maxShort))
	w.Bool(d.Reload)
	w.Bool(d.OfferSuppress)
	return w.Out()
}

func DecodeDialog(b []byte) (Dialog, error) {
	r := wire.NewReader(b)
	d := Dialog{Client: r.U64(), Kind: r.Str(maxShort), Message: r.Str(maxDialogText), Default: r.Str(maxDialogText), Origin: r.Str(maxShort),
		Reload: r.Bool(), OfferSuppress: r.Bool()}
	if r.Done() != nil || !validDialogKind(d.Kind) {
		return Dialog{}, ErrBad
	}
	return d, nil
}

// DialogResult is the user's answer (engine.DialogResult).
type DialogResult struct {
	OK, Suppress, Abort bool
	Value               string
}

func EncodeDialogResult(d DialogResult) []byte {
	var w wire.Writer
	w.Bool(d.OK)
	w.Bool(d.Suppress)
	w.Bool(d.Abort)
	w.Str(clip(d.Value, maxDialogText))
	return w.Out()
}

func DecodeDialogResult(b []byte) (DialogResult, error) {
	r := wire.NewReader(b)
	d := DialogResult{OK: r.Bool(), Suppress: r.Bool(), Abort: r.Bool(), Value: r.Str(maxDialogText)}
	if r.Done() != nil {
		return DialogResult{}, ErrBad
	}
	return d, nil
}

// OpenTab is a new tab a page asks for: a target=_blank link, a form, a
// window.open (without an opener across processes).
type OpenTab struct {
	Client         uint64
	URL            string
	Initiator      string // URL of the opening document (a claim)
	ReferrerPolicy string
	Sandboxed      bool   // the new tab inherits sandboxing flags
	SandboxAllow   string // its allow-* tokens
}

func EncodeOpenTab(o OpenTab) []byte {
	var w wire.Writer
	w.Str(clip(o.URL, maxURL))
	w.Str(clip(o.Initiator, maxURL))
	w.Str(clip(o.ReferrerPolicy, maxShort))
	w.Bool(o.Sandboxed)
	allow := o.SandboxAllow
	if len(allow) > maxShort {
		allow = "" // never cut: a cut token could become a valid one
	}
	w.Str(allow)
	w.U64(o.Client)
	return w.Out()
}

func DecodeOpenTab(b []byte) (OpenTab, error) {
	r := wire.NewReader(b)
	o := OpenTab{URL: r.Str(maxURL), Initiator: r.Str(maxURL), ReferrerPolicy: r.Str(maxShort), Sandboxed: r.Bool(), SandboxAllow: r.Str(maxShort), Client: r.U64()}
	if r.Done() != nil || o.URL == "" {
		return OpenTab{}, ErrBad
	}
	return o, nil
}

// Download is a download a page started (a download link, a navigation
// whose response is to be saved). Transfer names a retained local response;
// otherwise the browser fetches the link with its document records' authority.
type Download struct {
	Transfer       uint64 // response retained by child, pulled with KDownloadBody
	URL            string
	Method         string // "" or GET, POST
	Body           []byte
	ContentType    string
	Initiator      string // URL of the document that started it (a claim)
	Suggested      string // <a download> name
	ReferrerPolicy string
	NoReferrer     bool
	Frame          bool
}

func EncodeDownload(d Download) []byte {
	var w wire.Writer
	w.U64(d.Transfer)
	w.Str(clip(d.URL, maxURL))
	w.Str(clip(d.Method, maxShort))
	if len(d.Body) > MaxDownloadBody {
		d.Body = nil
	}
	w.Bytes(d.Body)
	w.Str(clip(d.ContentType, maxShort))
	w.Str(clip(d.Initiator, maxURL))
	w.Str(clip(d.Suggested, maxShort))
	w.Str(clip(d.ReferrerPolicy, maxShort))
	w.Bool(d.NoReferrer)
	w.Bool(d.Frame)
	return w.Out()
}

func DecodeDownload(b []byte) (Download, error) {
	r := wire.NewReader(b)
	d := Download{Transfer: r.U64(), URL: r.Str(maxURL), Method: r.Str(maxShort), Body: r.Bytes(MaxDownloadBody), ContentType: r.Str(maxShort),
		Initiator: r.Str(maxURL), Suggested: r.Str(maxShort), ReferrerPolicy: r.Str(maxShort), NoReferrer: r.Bool(), Frame: r.Bool()}
	switch d.Method {
	case "", "GET", "POST":
	default:
		return Download{}, ErrBad
	}
	if r.Done() != nil || d.URL == "" || d.Method != "POST" && len(d.Body) > 0 {
		return Download{}, ErrBad
	}
	d.Body = append([]byte(nil), d.Body...) // not the message buffer
	return d, nil
}

// PointerLock is a page's lock (On) or unlock of the pointer
// (KPointerLock), or its fullscreen request or exit (KFullscreen);
// Origin is the asking document's.
type PointerLock struct {
	On     bool
	Origin string
}

func (p PointerLock) Encode() []byte {
	var w wire.Writer
	w.Bool(p.On)
	w.Str(clip(p.Origin, maxShort))
	return w.Out()
}

func DecodePointerLock(b []byte) (PointerLock, error) {
	r := wire.NewReader(b)
	p := PointerLock{On: r.Bool(), Origin: r.Str(maxShort)}
	if r.Done() != nil {
		return PointerLock{}, ErrBad
	}
	return p, nil
}
