package host

import (
	"browser/engine"
	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type featureState struct {
	mu           sync.Mutex
	dragMu       sync.Mutex
	drag         bool
	paths        []string
	dropID       uint64
	dropAt       time.Time
	dropUsed     bool
	spellBusy    atomic.Bool
	saveBusy     atomic.Bool
	pdfBusy      atomic.Bool
	spellAt      time.Time
	spellCount   int
	stateAt      time.Time
	stateCount   int
	pdf          *netload.Response
	pdfAt        time.Time
	localSaveAt  time.Time
	localSaveDoc uint64
}

var dropIDs atomic.Uint64

func (t *Tab) SetScreen(s proto.Screen) error {
	return t.mux.Notify(proto.KScreen, proto.EncodeFeature(s))
}

// ExternalDrag is called only with OS events from the browser. The child sees
// one opaque handle, never an OS path. Only an accepted drop can redeem it.
func (t *Tab) ExternalDrag(e platform.DragEvent) {
	f := &t.features
	f.dragMu.Lock()
	defer f.dragMu.Unlock()
	f.mu.Lock()
	switch e.Kind {
	case platform.DragEnter:
		f.drag = true
		f.paths = nil
		f.dropUsed = true
	case platform.DragOver, platform.DragDrop, platform.DragLeave:
		if !f.drag {
			f.mu.Unlock()
			return
		}
	default:
		f.mu.Unlock()
		return
	}
	if len(e.Files) > 0 {
		f.paths = append([]string(nil), e.Files[:min(len(e.Files), platform.MaxDragFiles)]...)
	}
	e.HasFiles = e.HasFiles || len(f.paths) > 0
	e.Files = nil
	if e.Kind == platform.DragDrop {
		f.drag = false
		f.dropID = dropIDs.Add(1)
		f.dropAt = time.Now()
		f.dropUsed = false
		if len(f.paths) > 0 {
			e.Files = []string{strconv.FormatUint(f.dropID, 10)}
		}
	} else if e.Kind == platform.DragEnter || e.Kind == platform.DragOver {
		// Protected DataTransfer items reveal MIME types/counts, not paths.
		for _, path := range f.paths {
			ext := filepath.Ext(path)
			if len(ext) > 16 {
				ext = ""
			}
			e.Files = append(e.Files, "file"+ext)
		}
	} else if e.Kind == platform.DragLeave {
		f.drag = false
		f.paths = nil
		f.dropUsed = true
	}
	f.mu.Unlock()
	if e.Kind == platform.DragDrop && len(e.Text) > 0 {
		data := []byte(e.Text[:min(len(e.Text), 1<<20)])
		for off := 0; off < len(data); off += 65536 {
			part := append([]byte{0}, data[off:min(off+65536, len(data))]...)
			if off == 0 {
				part[0] = 1
			}
			if t.mux.Notify(proto.KDragText, part) != nil {
				return
			}
		}
	}
	e.Text = ""
	e.URIs = e.URIs[:min(len(e.URIs), 1000)]
	// Total URI data is also bounded by the message encoder.
	if b := proto.EncodeFeature(e); b != nil {
		t.mux.Notify(proto.KDrag, b)
	}
}
func (t *Tab) dropCall(m wire.Msg, r wire.Responder) {
	var id uint64
	if m.ID == 0 || len(m.Payload) > 24 || proto.DecodeFeature(m.Payload, &id) != nil {
		r.Error("invalid drop")
		return
	}
	f := &t.features
	f.mu.Lock()
	if id == 0 || id != f.dropID || f.dropUsed || time.Since(f.dropAt) > 30*time.Second {
		f.mu.Unlock()
		r.Error("no drop")
		return
	}
	f.dropUsed = true
	paths := f.paths
	f.paths = nil
	f.mu.Unlock()
	if !t.choosing.CompareAndSwap(false, true) {
		r.Error("busy")
		return
	}
	s := r.Stream()
	go func() {
		defer t.choosing.Store(false)
		files, err := engine.LoadChosenFiles(paths, false)
		if err != nil {
			files = nil
		}
		out := make([]ChosenFile, len(files))
		for i, v := range files {
			out[i] = ChosenFile{Name: v.Name, Type: v.Type, RelativePath: v.RelativePath, Data: v.Data, LastModified: v.LastModified}
		}
		sendFiles(s, out)
	}()
}
func (t *Tab) spellCall(m wire.Msg, r wire.Responder) {
	var q proto.SpellQuery
	if m.ID == 0 || proto.DecodeFeature(m.Payload, &q) != nil || len(q.Text) > 16000 || len(q.Lang) > 35 || q.Max < 0 || q.Max > 16 || q.Op < 1 || q.Op > 3 || t.o.Spell == nil {
		r.Error("invalid spelling query")
		return
	}
	f := &t.features
	f.mu.Lock()
	ok := time.Since(f.spellAt) >= time.Second || f.spellCount < 128
	if ok {
		if time.Since(f.spellAt) >= time.Second {
			f.spellAt = time.Now()
			f.spellCount = 0
		}
		f.spellCount++
	}
	f.mu.Unlock()
	if !ok || !f.spellBusy.CompareAndSwap(false, true) {
		r.Error("busy")
		return
	}
	focus := q.Op == 3 && t.consumeActivation() // a field's focus, not each check
	go func() {
		defer f.spellBusy.Store(false)
		var out proto.SpellResult
		if focus {
			if n, ok := t.o.Spell.(engine.SpellFieldNoter); ok {
				n.SpellFieldFocused()
			}
		}
		switch q.Op {
		case 1:
			for _, v := range t.o.Spell.Misspelled(q.Text, q.Lang) {
				if v[0] >= 0 && v[1] > v[0] && v[1] <= len(q.Text) && len(out.Ranges) < 4096 {
					out.Ranges = append(out.Ranges, v)
				}
			}
		case 2:
			if len(q.Text) <= 256 {
				for _, s := range t.o.Spell.Suggest(q.Text, q.Lang, q.Max) {
					if len(out.Suggestions) < q.Max && len(s) <= 256 {
						out.Suggestions = append(out.Suggestions, s)
					}
				}
			}
		case 3:
		}
		r.Reply(m.Kind, proto.EncodeFeature(out))
	}()
}

// Retain only bytes fetched by this browser for the current PDF document.
// A child cannot supply a response, filename, URL or incremental form update.
const maxSavedPDF = 64 << 20

func (t *Tab) keepPDF(resp *netload.Response, body *netload.Stream) (*netload.Response, *netload.Stream, error) {
	if len(resp.Body) > maxSavedPDF {
		return resp, body, nil // too large to keep: shown, not savable here
	}
	data := append([]byte(nil), resp.Body...)
	if body != nil {
		for {
			b, e := body.Next()
			if len(data)+len(b) > maxSavedPDF {
				// Too large to keep: the tab still gets all of it (as in
				// one process), without a browser copy to save.
				// The response head carries no body (it is bounded):
				// what was read goes first in the stream.
				v := *resp
				v.Body = nil
				rest := &pdfRest{head: append(data, b...), err: e, s: body}
				return &v, netload.NewRemoteStream(rest, 1<<30, body.Close), nil
			}
			data = append(data, b...)
			if e != nil {
				if !errors.Is(e, io.EOF) {
					return nil, nil, e
				}
				break
			}
		}
	}
	v := *resp
	v.Body = data
	v.Header = withoutSecretHeaders(resp).Header.Clone() // cookies stay in the jar
	f := &t.features
	f.mu.Lock()
	f.pdf = &v
	f.mu.Unlock()
	return &v, nil, nil
}

// pdfRest reads the rest of a PDF response past what keepPDF buffered.
type pdfRest struct {
	head []byte
	err  error
	s    *netload.Stream
}

func (r *pdfRest) Read(p []byte) (int, error) {
	for len(r.head) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		r.head, r.err = r.s.Next()
	}
	n := copy(p, r.head)
	r.head = r.head[n:]
	return n, nil
}
func (r *pdfRest) Close() error { r.s.Close(); return nil }

// SavePDFViewer is the browser's own save command (toolbar, Save page).
func (t *Tab) SavePDFViewer() bool { return t.savePDF(true) }

// savePDF saves the viewer's PDF: the browser's copy of a fetched one.
// Only the browser's own command (browser) may also let a local
// document's transfer count as the user's download: the tab's viewer
// button cannot, as the tab says what it shows.
func (t *Tab) savePDF(browser bool) bool {
	f := &t.features
	f.mu.Lock()
	v := f.pdf
	top, ok := t.net.Docs.Top()
	if browser && ok && v == nil && top.URL != nil && (top.URL.Scheme == "about" || top.URL.Scheme == "data" || top.URL.Scheme == "blob") && !top.DownloadsBlocked && t.o.OnDownload != nil && time.Since(f.pdfAt) >= time.Second {
		f.pdfAt = time.Now()
		f.localSaveAt = time.Now()
		f.localSaveDoc = uint64(top.ID)
		f.mu.Unlock()
		return t.Command(proto.Command{Op: proto.CmdSavePDF}) == nil
	}
	if !ok || v == nil || uint64(top.ID) != v.Client || top.URL == nil || v.URL == nil || top.URL.String() != v.URL.String() || top.DownloadsBlocked || t.o.OnDownload == nil || time.Since(f.pdfAt) < time.Second {
		f.mu.Unlock()
		return false
	}
	f.pdfAt = time.Now()
	copyResp := *v
	// The retained body is immutable; download readers only read it.
	copyResp.Body = v.Body
	f.mu.Unlock()
	t.life.mu.Lock()
	if t.life.downloads >= 4 {
		t.life.mu.Unlock()
		return false
	}
	t.life.downloads++
	t.life.mu.Unlock()
	var once sync.Once
	abort := func() { once.Do(func() { t.life.mu.Lock(); t.life.downloads--; t.life.mu.Unlock() }) }
	go t.deliverDownload(Download{Download: proto.Download{URL: copyResp.URL.String()}, Response: &copyResp, Abort: abort, UserInitiated: true})
	return true
}

// Match engine.uaForTop for a fixed embedder/loader identity.
func (t *Tab) desktopUA() string {
	fixed := t.o.UserAgent
	if fixed == "" && t.o.Loader != nil {
		fixed = t.o.Loader.UserAgent
	}
	if fixed != "" {
		if p := netload.UAProfileOf(fixed); p.Exact {
			return p.Identity.Resolve(true).UA
		}
	}
	return netload.DesktopSiteUA()
}

// State includes browser toolbar hints. A compromised process cannot make the
// browser refresh these faster than a bounded multiple of the display rate.
func (t *Tab) allowFeatureState() bool {
	f := &t.features
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.stateAt) >= time.Second {
		f.stateAt = time.Now()
		f.stateCount = 0
	}
	if f.stateCount >= 256 {
		return false
	}
	f.stateCount++
	return true
}

// Only a browser toolbar save can promote a local PDF transfer to an explicit
// user download. No HTTP URL or child-provided site name participates.
func (t *Tab) takeLocalPDFSave() bool {
	f := &t.features
	f.mu.Lock()
	defer f.mu.Unlock()
	top, ok := t.net.Docs.Top()
	if !ok || uint64(top.ID) != f.localSaveDoc || f.localSaveAt.IsZero() || time.Since(f.localSaveAt) > 5*time.Second {
		return false
	}
	f.localSaveAt = time.Time{}
	return true
}

// The MIME aliases accepted by engine.isPDFMIME also enter the viewer.
func viewerPDFType(s string) bool {
	switch s {
	case "application/pdf", "application/x-pdf", "application/acrobat", "text/pdf", "text/x-pdf":
		return true
	}
	return false
}
