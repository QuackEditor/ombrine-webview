package host

// What a tab's page asks of the browser's UI (proto/pageui.go). Each
// request is a claim of the tab: it is checked here against what the
// browser knows itself (its document records, the user input it sent)
// before the UI sees it.

import (
	"bufio"
	"context"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"browser/internal/origin"
	"browser/netload"
	"browser/platform"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// activationWindow is how long a user's click or key press lets the
// page open one tab (transient activation, as browsers do).
const activationWindow = 5 * time.Second

// activation is the user input the browser sent to the tab: the
// browser's own record of user activation, which the tab cannot forge.
type activation struct {
	mu       sync.Mutex
	last     time.Time    // last click or key press sent to the tab
	consumed bool         // a new tab used it
	dialog   bool         // a dialog is shown (one at a time)
	doc      broker.DocID // the top-level document shown at the last activation
}

func isActivation(ev platform.Event) bool {
	switch e := ev.(type) {
	case platform.KeyEvent:
		// As the engine (activation.go): Escape (leaving fullscreen or
		// a lock) and bare modifiers (a shortcut's start) are no gesture.
		return e.Down && !e.Repeat && e.Key != "Escape" && !isModifierKey(e.Key)
	case platform.MouseEvent:
		return e.Kind == platform.MouseDown
	}
	return false
}

// isModifierKey: as engine/platform.go.
func isModifierKey(k string) bool {
	switch k {
	case "Shift", "Control", "Alt", "AltGraph", "Meta", "CapsLock", "NumLock", "Super", "Hyper", "Fn", "Process", "Dead", "Compose":
		return true
	}
	return false
}

func (t *Tab) noteInput(ev platform.Event) {
	if isActivation(ev) {
		t.activated() // touch.go
	}
}

// consumeActivation reports whether the user activated the tab just
// now, and uses that activation up.
func (t *Tab) consumeActivation() bool {
	t.act.mu.Lock()
	defer t.act.mu.Unlock()
	if t.act.consumed || t.act.last.IsZero() || time.Since(t.act.last) > activationWindow {
		return false
	}
	t.act.consumed = true
	return true
}

// consumeActivationAfter is consumeActivation for input at or after at.
func (t *Tab) consumeActivationAfter(at time.Time) bool {
	t.act.mu.Lock()
	defer t.act.mu.Unlock()
	if t.act.consumed || t.act.last.IsZero() || t.act.last.Before(at) || time.Since(t.act.last) > activationWindow {
		return false
	}
	t.act.consumed = true
	return true
}

func (t *Tab) lastActivation() time.Time {
	t.act.mu.Lock()
	defer t.act.mu.Unlock()
	return t.act.last
}

// activationDoc is lastActivation with the top-level document the
// browser had committed when that input was sent.
func (t *Tab) activationDoc() (time.Time, broker.DocID) {
	t.act.mu.Lock()
	defer t.act.mu.Unlock()
	return t.act.last, t.act.doc
}

// noteActivation records an activation now (act.mu held).
func (t *Tab) noteActivationLocked() {
	t.act.last, t.act.consumed = time.Now(), false
	t.act.doc = 0
	if t.net == nil {
		return
	}
	if top, ok := t.net.Docs.Top(); ok {
		t.act.doc = top.ID
	}
}

// doc returns the document of this tab whose URL is claimed, else the
// top-level document; ok is false before the first commit.
func (t *Tab) doc(claimed string) (broker.Doc, bool) {
	top, ok := t.net.Docs.Top()
	if claimed == "" || !ok {
		return top, ok
	}
	if d, ok := t.net.Docs.Find(func(d broker.Doc) bool { return d.URL.String() == claimed }); ok {
		return d, true
	}
	// The top document's URL after a fragment or history.pushState
	// change: still that document, if of its origin.
	if u, err := url.Parse(claimed); err == nil && (u.Scheme == "http" || u.Scheme == "https") && top.Origin != "" && origin.FromURL(u).String() == top.Origin {
		return top, true
	}
	// Anything else (about:blank or srcdoc of some frame, a claim the
	// browser cannot place) acts as an opaque document, never as the
	// top-level one.
	return broker.Doc{URL: &url.URL{Scheme: "about", Opaque: "blank"}}, true
}

// Opener is a document of a tab, from the browser's records: the
// authority a new tab it opens navigates with (Tab.NavigateFrom).
type Opener struct {
	doc broker.Doc
	// ctx: top and cross were recorded with doc (withContext).
	ctx   bool
	top   *url.URL
	cross bool
}

// FetchContext is the context of a request made for a document: what
// the browser sends as initiator, referrer and cookie context.
type FetchContext struct {
	Initiator, TopLevel *url.URL // nil: none
	Origin              string   // the initiator's origin, "null" for an opaque one
	NoReferrer          bool
	CrossSiteAncestor   bool
	Frame               bool // a document in a frame (not the top level)
}

// withContext records the tab's top-level document and d's cookie
// context in an opener for d, as for the downloads d starts.
func (t *Tab) withContext(d broker.Doc) Opener {
	if key, ok := t.blobKey(uint64(d.ID)); ok {
		d.BlobPartition = key.part
	}
	o := Opener{doc: d, ctx: true, cross: t.downloadCrossSite(d)}
	if top, ok := t.net.Docs.Top(); ok {
		o.top = top.URL
		if top.Origin == "" {
			o.top = &url.URL{Scheme: "about", Opaque: "blank"}
		}
	}
	return o
}

// FetchContext is the context for a request made for the opener's
// document, as the broker gives its own: an opaque document has an
// opaque initiator and no referrer, and a document whose cookie context
// is unknown is cross-site.
func (o Opener) FetchContext() FetchContext {
	c := FetchContext{Initiator: o.doc.URL, Origin: o.doc.Origin, TopLevel: o.top, CrossSiteAncestor: o.cross || !o.ctx,
		Frame: o.doc.Parent != 0}
	if o.doc.Origin == "" || o.doc.URL == nil {
		c.Initiator, c.Origin, c.NoReferrer = &url.URL{Scheme: "about", Opaque: "blank"}, "null", true
		c.CrossSiteAncestor = true
	}
	return c
}

// OpenerFromURL is an opener known only by its URL: a page of the
// browser process, whose engine set it (never a tab's claim). An
// unparsable or empty URL is an opaque opener.
func OpenerFromURL(s string) Opener {
	u, err := url.Parse(s)
	if err != nil || s == "" || u.Scheme == "" {
		return Opener{doc: broker.Doc{URL: &url.URL{Scheme: "about", Opaque: "blank"}}}
	}
	d := broker.Doc{URL: u}
	if o := origin.FromURL(u); !o.IsOpaque() {
		d.Origin = o.Serialize()
	}
	return Opener{doc: d}
}

// Opaque reports whether the opener has an opaque origin (a sandboxed
// document): its URL gives no authority.
func (o Opener) Opaque() bool { return o.doc.Origin == "" }

// URL is the opener document's URL.
func (o Opener) URL() string {
	if o.doc.URL == nil {
		return ""
	}
	return o.doc.URL.String()
}

// OpenTab is a new tab the page asked for and the browser allowed.
type OpenTab struct {
	URL            string
	From           Opener
	ReferrerPolicy string
	Sandboxed      bool
	SandboxAllow   string
}

// Download is a download the page started, with the browser's record
// of its initiator and of the user's last activation of the tab.
type Download struct {
	UserInitiated bool
	Response      *netload.Response
	Stream        *netload.Stream
	Abort         func()
	proto.Download
	Initiator         *url.URL // a document of the tab (nil before the first commit)
	TopLevel          *url.URL
	Origin            string // the initiator's serialized origin ("null": opaque)
	Activation        time.Time
	CrossSiteAncestor bool
}

func (t *Tab) dialog(m wire.Msg, r wire.Responder) {
	d, err := proto.DecodeDialog(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	if d.Kind == "beforeunload" {
		t.life.mu.Lock()
		allowed := ((!t.life.closeAsked.IsZero() && time.Since(t.life.closeAsked) < 1500*time.Millisecond) || (!t.life.navAsked.IsZero() && time.Since(t.life.navAsked) < 1500*time.Millisecond)) && !t.life.closePrompt && t.unloadActive.Load()
		if top, ok := t.net.Docs.Top(); !ok || top.ModalsBlocked {
			allowed = false
		}
		if allowed {
			t.life.closePrompt = true
		}
		t.life.mu.Unlock()
		if !allowed {
			r.Reply(proto.KDialog, proto.EncodeDialogResult(proto.DialogResult{OK: true}))
			return
		}
	}
	t.act.mu.Lock()
	busy := t.act.dialog
	t.act.dialog = true
	t.act.mu.Unlock()
	if busy || t.o.OnDialog == nil {
		if d.Kind == "beforeunload" {
			t.life.mu.Lock()
			t.life.closePrompt = false
			ch := t.life.closeResult
			t.life.mu.Unlock()
			if ch != nil {
				select {
				case ch <- true:
				default:
				}
			}
		}
		if !busy {
			t.endDialog()
		}
		r.Reply(proto.KDialog, proto.EncodeDialogResult(proto.DialogResult{})) // dismissed
		return
	}
	// The origin the dialog names: the claimed one if a document of the
	// tab has it, else the top-level document's.
	top, ok := t.net.Docs.Top()
	if _, has := t.net.Docs.Find(func(v broker.Doc) bool { return v.Origin != "" && v.Origin == d.Origin }); !has {
		d.Origin = "null"
		if ok && top.Origin != "" {
			d.Origin = top.Origin
		}
	}
	go func() {
		defer t.endDialog()
		res := t.o.OnDialog(d, r.Canceled())
		if d.Kind == "beforeunload" {
			t.life.mu.Lock()
			ch := t.life.closeResult
			t.life.mu.Unlock()
			if ch != nil {
				ok := res.OK && !res.Abort
				select {
				case <-r.Canceled():
					ok = true
				default:
				}
				select {
				case ch <- ok:
				default:
				}
			}
		}
		r.Reply(proto.KDialog, proto.EncodeDialogResult(res))
	}()
}

func (t *Tab) endDialog() {
	t.act.mu.Lock()
	t.act.dialog = false
	t.act.mu.Unlock()
}

func (t *Tab) openTab(m wire.Msg) {
	o, err := proto.DecodeOpenTab(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	u, err := url.Parse(o.URL)
	// An app process never opens web tabs: apps navigate only inside
	// themselves, whatever document of theirs asks (netload/widget.go).
	if err != nil || t.o.OnOpenTab == nil || t.o.Widget != "" {
		return
	}
	// Only with a fresh user activation (one tab per click or key), to
	// a web URL; the opener is a document the browser committed.
	if (u.Scheme != "blob" && (u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Hostname() == "")) || !t.consumeActivation() {
		return
	}
	var from broker.Doc
	var ok bool
	if o.Client != 0 {
		from, ok = t.net.Docs.Get(broker.DocID(o.Client))
	} else {
		from, ok = t.doc(o.Initiator)
	}
	if !ok {
		return
	}
	if u.Scheme == "blob" {
		key, ok := t.blobKey(uint64(from.ID))
		if !ok {
			return
		}
		if _, ok = t.blobLookup(u.String(), &key); !ok {
			return
		}
	}
	// A sandboxed popup (the tab's claim: it only restricts the new tab
	// compared with a plain popup) gets its own tab process with those
	// flags (Options.Sandbox). A document the browser recorded as
	// sandboxed may not open an unsandboxed one: the claim that its
	// flags let popups escape the sandbox is refused, so a tab cannot
	// move a page out of its sandbox.
	if from.Sandbox && !o.Sandboxed {
		return
	}
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if !t.closed {
		t.o.OnOpenTab(OpenTab{URL: u.String(), From: t.withContext(from), ReferrerPolicy: o.ReferrerPolicy, Sandboxed: o.Sandboxed, SandboxAllow: o.SandboxAllow})
	}
}

func (t *Tab) download(m wire.Msg) {
	d, err := proto.DecodeDownload(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	u, err := url.Parse(d.URL)
	if err != nil || t.o.OnDownload == nil {
		return
	}
	switch u.Scheme {
	case "http", "https":
		// The browser fetches these itself: bytes from the tab would be
		// saved as that site's file without the site ever sending them.
		if u.User != nil || u.Opaque != "" || u.Hostname() == "" || d.Transfer != 0 {
			return
		}
	case "data", "blob":
		if d.Transfer == 0 {
			return
		}
	default:
		return
	}
	// What a link or a form sends, as for navigations (broker): GET, or
	// a form's POST; anything else would need a CORS preflight.
	switch strings.ToUpper(d.Method) {
	case "", "GET":
		if len(d.Body) > 0 || d.ContentType != "" {
			return
		}
		d.Method = ""
	case "POST":
		if !broker.FormContentType(d.ContentType) {
			return
		}
		d.Method = "POST"
	default:
		return
	}
	from, ok := t.doc(d.Initiator)
	if !ok || from.DownloadsBlocked {
		return
	}
	// An opaque document (sandboxed, CSP sandbox) has no URL authority:
	// an opaque initiator and no referrer, as the broker does for its
	// navigations.
	opaque := &url.URL{Scheme: "about", Opaque: "blank"}
	dl := Download{Download: d, Initiator: from.URL, Activation: t.lastActivation(), Origin: from.Origin}
	if from.Origin == "" {
		dl.Origin, dl.Initiator, dl.NoReferrer = "null", opaque, true
	}
	if top, ok := t.net.Docs.Top(); ok {
		dl.TopLevel = top.URL
		if top.Origin == "" {
			dl.TopLevel = opaque
		}
	}
	// Derive the cookie context from the recorded ancestor chain.
	dl.CrossSiteAncestor = t.downloadCrossSite(from)
	dl.Frame = from.Parent != 0 || d.Frame
	if u.Scheme == "blob" {
		key, ok := t.blobKey(uint64(from.ID))
		if !ok {
			return
		}
		if _, ok = t.blobLookup(d.URL, &key); !ok {
			return
		}
		dl.UserInitiated = t.takeLocalPDFSave()
		resp, e := t.fetchBlob(netload.Request{URL: u, Method: "GET"}, &from)
		if e != nil {
			return
		}
		t.life.mu.Lock()
		if t.life.downloads >= 4 {
			t.life.mu.Unlock()
			return
		}
		t.life.downloads++
		t.life.mu.Unlock()
		go func() {
			var once sync.Once
			dl.Abort = func() { once.Do(func() { t.life.mu.Lock(); t.life.downloads--; t.life.mu.Unlock() }) }
			handed := false
			defer func() {
				if !handed {
					dl.Abort()
				}
			}()
			// Release the child's transfer without accepting its claimed bytes.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, body, _ := t.mux.CallStream(ctx, proto.KDownloadBody, proto.EncodeMenuID(d.Transfer))
			if body != nil {
				body.Close()
			}
			dl.Transfer = 0
			dl.Response = resp
			handed = true
			t.deliverDownload(dl)
		}()
		return
	}
	// The browser's download limiter decides with the activation.
	if d.Transfer != 0 {
		dl.UserInitiated = t.takeLocalPDFSave()
		t.receiveDownload(dl)
		return
	}
	t.life.mu.Lock()
	if t.life.downloads >= 4 {
		t.life.mu.Unlock()
		return
	}
	t.life.downloads++
	t.life.mu.Unlock()
	go func() {
		defer func() { t.life.mu.Lock(); t.life.downloads--; t.life.mu.Unlock() }()
		t.deliverDownload(dl)
	}()
}

func (t *Tab) downloadCrossSite(d broker.Doc) bool {
	top, ok := t.net.Docs.Top()
	if !ok {
		return true
	}
	site := netload.CookiePartitionKey(top.URL)
	for i := 0; i < broker.MaxDocs; i++ {
		if d.Origin == "" || site == "" || netload.CookiePartitionKey(d.URL) != site {
			return true
		}
		if d.Parent == 0 {
			return false
		}
		d, ok = t.net.Docs.Get(d.Parent)
		if !ok {
			return true
		}
	}
	return true
}

// NavigateFrom navigates the tab's page as a navigation opener started:
// a link it opened in this new tab. The request carries the opener's
// URL as initiator and referrer, not the browser's own authority.
func (t *Tab) NavigateFrom(u string, from Opener, refPolicy string) error {
	if t.net == nil {
		return broker.ErrDenied
	}
	pu, err := url.Parse(u)
	if err != nil {
		return err
	}
	if pu.Scheme != "blob" && (pu.Scheme != "http" && pu.Scheme != "https" || pu.Opaque != "" || pu.Hostname() == "" || pu.User != nil) {
		return broker.ErrDenied
	}
	pu, err = netload.ParseURL(u)
	if err != nil {
		return err
	}
	tok := t.net.IssueNavTokenFrom(pu, from.doc, refPolicy)
	if tok == 0 {
		return broker.ErrDenied
	}
	return t.mux.Notify(proto.KNavigate, proto.Navigate{URL: pu.String(), Token: tok}.Encode())
}

// stderrPipe gives a tab process a pipe for its stderr, never the
// browser's own (a terminal a compromised tab could write control
// sequences or ioctls to): its lines are copied to the browser's
// stderr, made printable, at most maxStderr bytes per tab.
func stderrPipe() (w *os.File, err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	go func() {
		defer r.Close()
		const maxStderr = 1 << 20
		br := bufio.NewReaderSize(io.LimitReader(r, maxStderr), 4096)
		for {
			line, err := br.ReadSlice('\n')
			if len(line) > 0 {
				os.Stderr.Write(append([]byte("tab: "), printable(line)...))
			}
			if err == bufio.ErrBufferFull {
				continue
			}
			if err != nil {
				io.Copy(io.Discard, r)
				return
			}
		}
	}()
	return w, nil
}

func printable(b []byte) []byte {
	nl := len(b) > 0 && b[len(b)-1] == '\n'
	if nl {
		b = b[:len(b)-1]
	}
	out := make([]byte, 0, len(b)+1)
	for _, c := range string(b) { // invalid UTF-8 reads as U+FFFD
		if c != '\t' && (unicode.IsControl(c) || c == utf8.RuneError) {
			c = '?'
		}
		out = utf8.AppendRune(out, c)
	}
	if nl {
		out = append(out, '\n')
	}
	return out
}
