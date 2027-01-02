// Package tab is the tab process's side of docs/tab-isolation.md: it runs
// one engine.Page inside the sandbox, sends its frames through the shared
// memory and asks the browser for every network request. Importing it
// installs its entry point in tabproc.
package tab

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"browser/a11y"
	"browser/download"
	"browser/engine"
	"browser/netload"
	"browser/platform"
	"browser/platform/sandbox"
	"browser/profile/idb"
	"browser/tabproc"
	"browser/tabproc/broker"
	"browser/tabproc/frames"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func init() { tabproc.SetMain(Main) }

// Main serves the browser until the connection ends.
func Main(c *sandbox.Child) {
	// No back-forward cache: a document restored from it would come
	// back without the browser committing it, so the browser's record of
	// the tab's document (the address bar, the authority of its
	// requests) would lag. Every history step goes through the browser.
	engine.SetBFCacheMode(nil, engine.BFCacheOff)
	// The sandbox denies the system's audio services (CoreAudio crashed
	// the process on macOS, #33): never open them here; the browser
	// plays the tab's sound (audio.go, set below).
	platform.DisableAudioOutput()
	t := &tab{shm: c.Shm, kick: make(chan struct{}, 1), stop: make(chan struct{}), muxReady: make(chan struct{}), names: make(chan string, 1)}
	// One worker: navigations and input events must keep their order,
	// and every handler here returns at once.
	// MaxStreams as the host's (tabproc/host/host.go): the streams of this
	// tab's calls are counted on both sides, and the host refuses past it.
	t.mux = wire.NewMux(wire.NewMsgConn(c.Conn), t.handle, wire.MuxOptions{Workers: 1, Queue: 1024, MaxStreams: 512})
	// Cameras, microphones and screens are the browser's (capture.go).
	t.capture = &remoteCapture{t: t}
	platform.SetCaptureBackend(t.capture)
	platform.SetAudioOutput(t.openAudio) // audio.go
	close(t.muxReady)
	if err := c.Ready(nil); err != nil {
		c.Fail(err)
	}
	go t.publish()
	// This goroutine stays on the main thread (platform/helper locks it
	// there): it names the process when the browser asks.
	for done := false; !done; {
		select {
		case <-t.mux.Done():
			done = true
		case name := <-t.names:
			setProcName(name)
		}
	}
	close(t.stop)
	t.failAudio() // audio.go: no writer waits for a browser that is gone
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p != nil {
		p.Abandon()
	}
}

// navToken is the browser's token for one navigation it asked for.
type navToken struct {
	url string
	tok uint64
}

// maxNavTokens bounds the navigations remembered (the browser's tokens
// are one-use: an unused one is just forgotten).
const maxNavTokens = 16

type tab struct {
	hardware     hardwareCache
	axMirror     *a11y.Mirror
	axSession    uint64
	credentialMu sync.Mutex
	conditional  map[uint64]*conditionalCredential
	downloadsMu  sync.Mutex
	downloads    map[uint64]*downloadTransfer

	webStorageMu sync.Mutex
	webStorage   map[uint64]*remoteStorage
	artwork      image.Image // the media session's, last sent (page goroutine; artwork.go)
	shm          []byte
	mux          *wire.Mux
	muxReady     chan struct{} // closed once mux is set (handle waits for it)
	kick         chan struct{}
	stop         chan struct{}
	names        chan string    // KProcName, for the main goroutine
	perm         perms          // perm.go
	capture      *remoteCapture // capture.go
	spellGen     atomic.Uint64
	featureMu    sync.Mutex
	dragText     []byte
	screen       platform.ScreenInfo
	screenOK     bool
	storageMu    sync.Mutex // The host assembles one app storage request at a time across all documents.

	mu         sync.Mutex
	page       *engine.Page
	bench      *benchEval // Init.Bench only (bench.go)
	producer   *frames.Producer
	epoch      uint32
	dirty      bool       // a frame since the last publication
	navTokens  []navToken // the browser's navigations, newest last
	state      proto.State
	seq        uint64
	top        uint64                         // the browser's ID of the current top-level document
	topLocal   bool                           // top is the opaque record of a local document (data:, about:blank)
	holds      []func()                       // HoldTouchScroll releases, oldest first (touch.go)
	audio      map[uint32]*audioOut           // open output streams (audio.go)
	audioEnded map[uint32]proto.AudioOutState // ends reported before the open's answer
}

func (t *tab) handle(m wire.Msg, r wire.Responder) {
	<-t.muxReady // t.mux is set (the mux may deliver before NewMux returns)
	switch m.Kind {
	case proto.KMisc:
		t.miscMessage(m, r)
	case proto.KBenchEval:
		t.benchMessage(m, r) // bench.go
	case proto.KBenchLoop:
		t.benchLoopMessage(r)
	case proto.KAccessibility, proto.KAccessibilityAction, proto.KAccessibilityText:
		t.accessibility(m, r)
	case proto.KPrint:
		t.printMessage(m, r)
	case proto.KLifecycle, proto.KConfirmClose, proto.KStopScript, proto.KStopOOM, proto.KDiscard:
		t.lifecycle(m, r)
	case proto.KDragText:
		t.featureMu.Lock()
		if len(m.Payload) > 0 && len(m.Payload) <= 65537 {
			if m.Payload[0] == 1 {
				t.dragText = nil
			}
			if len(t.dragText)+len(m.Payload)-1 <= 1<<20 {
				t.dragText = append(t.dragText, m.Payload[1:]...)
			}
		}
		t.featureMu.Unlock()
	case proto.KScreen:
		t.screenMessage(m.Payload)
	case proto.KDrag:
		t.dragMessage(m.Payload)
	case proto.KDownloadBody:
		t.downloadBody(m, r)
	case proto.KInit:
		in, err := proto.DecodeInit(m.Payload, int64(len(t.shm)))
		if err != nil {
			r.Error(err.Error())
			return
		}
		if err := t.start(in); err != nil {
			r.Error(err.Error())
			return
		}
		r.Reply(proto.KInit, nil)
	case proto.KResize:
		rs, err := proto.DecodeResize(m.Payload, int64(len(t.shm)))
		t.mu.Lock()
		p := t.page
		if err == nil && p != nil {
			t.epoch++
			t.producer = frames.NewProducer(t.shm, rs.Layout)
			t.dirty = true
		}
		t.mu.Unlock()
		if err != nil || p == nil {
			r.Error("bad resize")
			return
		}
		p.SendInput(platform.ResizeEvent{W: rs.W, H: rs.H})
		r.Reply(proto.KResize, nil)
		t.poke()
	case proto.KNavigate:
		nv, err := proto.DecodeNavigate(m.Payload)
		t.mu.Lock()
		p := t.page
		if err == nil && nv.Token != 0 {
			if len(t.navTokens) == maxNavTokens {
				t.navTokens = t.navTokens[1:]
			}
			// view-source: fetches the URL it shows.
			t.navTokens = append(t.navTokens, navToken{strings.TrimPrefix(nv.URL, "view-source:"), nv.Token})
		}
		if err == nil && nv.Local != 0 {
			t.top, t.topLocal = nv.Local, true
		}
		t.mu.Unlock()
		if err == nil && p != nil {
			p.Navigate(nv.URL)
		}
	case proto.KRestore:
		rs, err := proto.DecodeRestore(m.Payload)
		if err != nil {
			break
		}
		t.mu.Lock()
		p := t.page
		if rs.Token != 0 {
			if len(t.navTokens) == maxNavTokens {
				t.navTokens = t.navTokens[1:]
			}
			t.navTokens = append(t.navTokens, navToken{rs.Entries[rs.Current].URL, rs.Token})
		}
		t.mu.Unlock()
		if p != nil {
			es := make([]engine.SessionEntry, len(rs.Entries))
			for i, e := range rs.Entries {
				es[i] = engine.SessionEntry{URL: e.URL, Title: e.Title}
			}
			p.RestoreHistoryAt(es, rs.Current, rs.ScrollX, rs.ScrollY)
		}
	case proto.KRefreshPrivacy:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if p != nil && len(m.Payload) == 0 {
			p.RefreshDocumentRules()
		}
	case proto.KPrivacyState, proto.KPick:
		t.privacyCommand(m, r)
	case proto.KDisplay:
		d, err := proto.DecodeDisplay(m.Payload)
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if err == nil && p != nil {
			applyDisplay(p, d)
		}
	case proto.KSessionHistory:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if p == nil || m.ID == 0 {
			r.Error("no page")
			return
		}
		// answered from the page's loop: the one mux worker goes on
		p.SessionHistory(func(es []engine.SessionEntry, cur int) {
			rs := proto.Restore{Current: cur}
			for _, e := range es {
				rs.Entries = append(rs.Entries, proto.RestoreEntry{URL: e.URL, Title: e.Title, Post: e.Post})
			}
			if b := rs.Encode(); b != nil {
				r.Reply(proto.KSessionHistory, b)
			} else {
				r.Error("no history")
			}
		})
	case proto.KInput:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if proto.IsTouchInput(m.Payload) {
			if in, err := proto.DecodeTouchInput(m.Payload); err == nil && p != nil {
				t.touch(p, in) // touch.go
			}
			break
		}
		ev, err := proto.DecodeInput(m.Payload)
		if err == nil && p != nil {
			p.SendInput(ev)
		}
	case proto.KVisible:
		v, err := proto.DecodeFlag(m.Payload)
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if err == nil && p != nil {
			p.SetVisible(v)
			t.reportFeatures(p)
		}
	case proto.KMediaAction:
		if a, err := proto.DecodeMediaAction(m.Payload); err == nil {
			t.mu.Lock()
			p := t.page
			t.mu.Unlock()
			if p != nil {
				p.MediaAction(proto.MediaActions[a.Action], a.Seek)
			}
		}
	case proto.KSearchLocal:
		t.searchLocal(m.Payload) // search.go (a bad one changes nothing)
	case proto.KCommand:
		c, err := proto.DecodeCommand(m.Payload)
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if err != nil || p == nil {
			break
		}
		switch c.Op {
		case proto.CmdSavePDF:
			p.SavePDFViewer()
		case proto.CmdDesktopSite:
			p.SetDesktopSite(c.N != 0)
		case proto.CmdReader:
			p.ToggleReader()
		case proto.CmdPDFZoom:
			p.PDFZoomStep(int(c.N))
		case proto.CmdRecheckSpelling:
			t.spellGen.Add(1)
			p.RecheckSpelling()
		case proto.CmdBack:
			p.Back()
		case proto.CmdForward:
			p.Forward()
		case proto.CmdGoTo:
			p.GoToOffset(int(c.N))
		case proto.CmdReloadSetting:
			p.ReloadForSetting(engine.ReloadNoticeReason(c.Str))
		case proto.CmdReload:
			p.Reload()
		case proto.CmdRefreshPassword:
			p.RefreshPasswordState()
		case proto.CmdStop:
			p.Stop()
		case proto.CmdFind:
			p.Find(c.Str, engine.FindOptions{Backward: c.Flags&proto.FindBackward != 0, FindNext: c.Flags&proto.FindNext != 0, CaseSensitive: c.Flags&proto.FindCase != 0})
		case proto.CmdStopFind:
			p.StopFind(c.Flags&proto.FindSelect != 0)
		case proto.CmdZoom:
			p.SetZoom(c.F)
		case proto.CmdRevealEditable:
			p.RevealFocusedEditable()
		case proto.CmdAllowSelection:
			p.AllowSelection()
		case proto.CmdCaretBrowsing:
			p.SetCaretBrowsing(c.N != 0)
		}
	case proto.KAudioOutState:
		t.audioState(m.Payload) // audio.go
	case proto.KInspectDOM, proto.KMarkDOM:
		t.inspectDOM(m, r)
	case proto.KContextImage:
		t.contextImage(m.Payload, r) // menu.go
	case proto.KSheetDone:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		t.sheetDone(p, m.Payload) // sheet.go
	case proto.KTrim:
		images, err := proto.DecodeFlag(m.Payload)
		t.mu.Lock()
		p, pr := t.page, t.producer
		t.mu.Unlock()
		if err == nil && p != nil {
			// The engine drops frames, tiles and caches; the frame slots
			// go back to the system (the next frame is then complete),
			// and so does the freed heap: the scavenger alone would keep
			// it for minutes.
			p.TrimMemory(images)
			if pr != nil {
				pr.Release()
			}
			go debug.FreeOSMemory()
		}
	case proto.KFrameAck:
		a, err := proto.DecodeFrameAck(m.Payload)
		t.mu.Lock()
		if err == nil && t.producer != nil {
			t.producer.Ack(a.Slot, a.Gen)
		}
		t.mu.Unlock()
		t.poke()
	case proto.KPermState:
		t.clearHardwarePolicy()
		s, err := proto.DecodePermState(m.Payload)
		if err != nil {
			r.Error("bad permission state")
			return
		}
		t.permState(s)
	case proto.KNotifyEvent:
		e, err := proto.DecodeNotifyEvent(m.Payload)
		if err != nil {
			r.Error("bad notification event")
			return
		}
		t.notifyEvent(e)
	case proto.KCaptureDevicesChanged:
		t.capture.devicesChanged()
	case proto.KStopSelfCapture:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if p != nil {
			p.StopDisplayCapture() // ends the page's capture of this tab
		}
	case proto.KFullscreenState:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if p != nil && len(m.Payload) == 1 {
			p.SetFullscreenState(m.Payload[0] == 1)
		}
	case proto.KPointerUnlock:
		t.mu.Lock()
		p := t.page
		t.mu.Unlock()
		if p != nil {
			p.SetPointerLockState(false)
		}
	case proto.KProcName:
		name, err := proto.DecodeProcName(m.Payload)
		if err != nil {
			r.Error("bad process name")
			return
		}
		// The main goroutine renames the process (its thread's name is
		// the process's); only the latest name matters.
		select {
		case <-t.names:
		default:
		}
		t.names <- name
	default:
		r.Error("unknown message")
	}
}

func (t *tab) start(in proto.Init) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.page != nil {
		return errors.New("tab: already started")
	}
	setZone(in.Zone) // zone.go: before the page's first Date
	t.producer = frames.NewProducer(t.shm, in.Layout)
	loader := &netload.Loader{Remote: &remote{t: t}}
	if in.Widget != "" {
		info := netload.WidgetInfo{Online: in.Online, Servers: strings.Split(in.Servers, "\n")}
		loader.Widgets = func(o string) (netload.WidgetInfo, bool) { return info, o == "app://"+in.Widget }
	}
	var area func(uint64) engine.StorageArea
	var db func(uint64) *idb.Factory
	if in.Widget != "" {
		db = func(client uint64) *idb.Factory {
			if in.Online {
				return nil
			}
			a := widgetStorage{t, client}
			data, ok := a.call(proto.StorageSnapshot, "", "")
			if !ok {
				return nil
			}
			return idb.NewReplica([]byte(data), func(name string, batch []byte) bool {
				op := byte(proto.StorageCommit)
				if batch == nil {
					op = proto.StorageDeleteDB
				}
				_, ok := a.call(op, name, string(batch))
				return ok
			})
		}
		area = func(client uint64) engine.StorageArea { return widgetStorage{t, client} }
	}
	onConsole := func(string, string) {}
	var scriptLimit time.Duration
	var tracer engine.Tracer
	if in.Bench { // bench.go: cmd/perfbench only
		t.bench = newBenchEval()
		onConsole = t.bench.console
		scriptLimit = 15 * time.Minute // as perfbench's in-process driver
		tracer = benchTracer{t.bench}
	}
	t.page = engine.NewPage(engine.Config{Tracer: tracer, Sandbox: engine.Sandbox{On: in.Sandbox, Allow: in.SandboxAllow}, ScriptTimeLimit: scriptLimit, NoSmoothScroll: in.Bench, RTCEnvironment: t.rtcEnvironment, RemoteHardwarePolicy: t.hardwarePolicy, RemoteBucket: t.storageBucket, LocalStorage: t.localStorage, SessionStorage: t.sessionStorage, Coordination: t.coordination, WidgetStorage: area, WidgetDatabase: db,
		Width: in.W, Height: in.H, DPR: in.DPR, UserAgent: in.UserAgent,
		Spell: remoteSpell{t}, Screen: t.screenInfo, OnExternalDrop: t.dropFiles,
		PrefersDark: in.Display.PrefersDark, ForcedDark: in.Display.ForcedDark, MediaPrefs: mediaPrefs(in.Display), // display.go
		DisplayScale:   in.Display.DisplayScale,
		DocumentRules:  t.documentRules,
		SiteJSTier:     t.siteTier,
		OnReloadNotice: func(n engine.ReloadNotice) { t.mux.Notify(proto.KReloadNotice, proto.EncodePrivacy(n)) },
		Loader:         loader, ScriptingEnabled: in.Scripting, MaxTouchPoints: in.MaxTouchPoints,
		MobileViewport: in.MobileViewport, PhoneUI: in.PhoneUI,
		Fonts: fonts, // files.go: nil but in the Android sandbox
		OnPointerLock: func(on bool, origin string) {
			t.mux.Notify(proto.KPointerLock, proto.PointerLock{On: on, Origin: origin}.Encode())
		},
		OnContextMenu:    t.contextMenu,              // menu.go
		OnChooseFiles:    t.chooseFiles,              // filechooser.go
		OnTextInputState: t.textInput,                // textinput.go
		OnCaretRect:      t.caretRect,                // textinput.go
		OnSelectSheet:    t.selectSheetFn(in.Sheets), // sheet.go
		OnPickerSheet:    t.pickerSheetFn(in.Sheets),
		BlobURLs:         t.blobFor, BlobDocument: t.blobDocument, LocalDocumentClient: t.localDocumentClient,
		RemotePasswords: true, OnPasswordChoose: t.passwordChoose, OnRemotePasswordOffer: t.passwordOffer, OnRemotePasswordPresave: t.passwordPresave, OnPasswordState: t.passwordState, PasskeyProxy: t.credentialFor,
		OnTouchSelection: t.touchSelection, // menu.go
		OnPrint: func() {
			t.mux.Notify(proto.KPrint, nil)
		},
		OnDocFavicon: t.favicon, // favicon.go
		OnFullscreen: func(on bool, origin string) {
			t.mux.Notify(proto.KFullscreen, proto.PointerLock{On: on, Origin: origin}.Encode())
		},
		OnCaptureState: t.captureState, // capture.go: the blocked state
		OnFrame: func(*image.RGBA, image.Rectangle) {
			t.mu.Lock()
			t.dirty = true
			t.mu.Unlock()
			t.poke()
		},
		OnFrameGone:  func(id uint64) { t.mux.Notify(proto.KFrameGone, proto.EncodeFrameGone(id)) },
		OpaqueClient: t.opaqueClient,
		SearchFetch:  t.searchFetch, // search.go
		Proceed:      t.proceed,     // proceed.go
		OnMediaSession: func(s engine.MediaSession) { // the OS media controls
			if s.ArtworkImage != t.artwork { // artwork.go; before the session it goes with
				t.artwork = s.ArtworkImage
				t.mux.Notify(proto.KMediaArtwork, artworkPNG(s.ArtworkImage))
			}
			t.mux.Notify(proto.KMediaSession, proto.MediaSession{Title: s.Title, Artist: s.Artist, Album: s.Album, State: s.State,
				Actions: s.Actions, Duration: s.Duration, Position: s.Position, Rate: s.Rate, HasPosition: s.HasPosition}.Fit().Encode())
		},
		OnReader: func(s engine.ReaderState) {
			t.setState(func(st *proto.State) { st.ReaderAvailable, st.ReaderActive = s.Available, s.Active })
		},
		OnPDFZoom: func(z float64, on bool) { t.setState(func(st *proto.State) { st.PDFZoom, st.PDF = z, on }) },
		OnTitle: func(s string) {
			t.setState(func(st *proto.State) { st.Title, st.HistoryClient = s, 0 })
		},
		OnHistoryTitle: func(client uint64, title string) {
			t.setState(func(st *proto.State) { st.Title, st.HistoryClient = title, client })
		},
		OnURL:            func(s string) { t.setState(func(st *proto.State) { st.URL = s }) },
		OnLoading:        func(b bool) { t.setState(func(st *proto.State) { st.Loading = b }) },
		OnSessionHistory: t.pushHistory,
		OnHistory: func(back, fwd bool) {
			t.setState(func(st *proto.State) { st.CanBack, st.CanForward = back, fwd })
		},
		OnStatus: func(s string) { t.setState(func(st *proto.State) { st.Status = s }) },
		OnCursor: func(c platform.Cursor) {
			if c < 0 || c >= 64 {
				c = platform.CursorDefault
			}
			t.setState(func(st *proto.State) { st.Cursor = uint8(c) })
		},
		OnFind: func(r engine.FindResult) {
			t.mux.Notify(proto.KFind, proto.EncodeFind(proto.FindResult{Query: r.Query, Active: int32(min(r.Active, 1<<20)), Total: int32(min(r.Total, 1<<20)), Final: r.Final, Capped: r.Capped}))
		},
		OnConsole: onConsole,
		Clipboard: clipboard{t}, // the browser's (clipboard.go)
		// perm.go: the browser decides
		OnPermissionRequest: t.permRequest,
		Notifier:            notifier{t},
		Location:            remoteLocation{t},
		OnJSDialog:          t.dialog,
		OnNewTab:            t.openTab,
		Downloads:           download.NewManager(download.Config{Forward: t.download}),
	})
	if !in.Display.SmoothScroll {
		t.page.SetSmoothScroll(false) // the profile's preference (no profile here)
	}
	return nil
}

func (t *tab) poke() {
	select {
	case t.kick <- struct{}{}:
	default:
	}
}

func (t *tab) setState(f func(*proto.State)) {
	t.mu.Lock()
	f(&t.state)
	t.seq++
	b := proto.EncodeState(t.state, t.seq)
	t.mu.Unlock()
	t.mux.Notify(proto.KState, b)
}

// publish copies frames into a free slot and announces them. The page
// presents from its own copy (ReadFrame), so a frame that finds both
// slots busy is sent, merged with later ones, once the browser has
// acknowledged one.
func (t *tab) publish() {
	for {
		select {
		case <-t.kick:
		case <-t.stop:
			return
		}
		t.mu.Lock()
		p, pr, epoch, dirty := t.page, t.producer, t.epoch, t.dirty
		t.mu.Unlock()
		if p == nil || pr == nil || !dirty {
			continue
		}
		var a frames.Announce
		ok := false
		p.ReadFrame(func(img *image.RGBA, changed image.Rectangle) {
			if img != nil {
				a, ok = pr.Publish(img, changed)
			}
		})
		if !ok {
			continue // both slots busy (or no frame): an ack pokes again
		}
		t.mu.Lock()
		if t.epoch == epoch {
			t.dirty = false
		}
		t.mu.Unlock()
		if t.mux.Notify(proto.KFrame, proto.EncodeFrame(epoch, a)) != nil {
			return
		}
		t.reportScale(p) // touch.go
		t.reportFeatures(p)
	}
}

// remote is the tab's network: every request goes to the browser, which
// builds it from its own record of the document (broker.Net).
type remote struct{ t *tab }

func (n *remote) Fetch(ctx context.Context, req *netload.Request) (*netload.Response, error) {
	resp, s, err := n.FetchStream(ctx, req)
	if err != nil || s == nil {
		return resp, err
	}
	defer s.Close()
	rest, err := s.ReadAll()
	if err != nil {
		return nil, err
	}
	resp.Body = append(resp.Body, rest...)
	return resp, nil
}

func (n *remote) FetchStream(ctx context.Context, req *netload.Request) (*netload.Response, *netload.Stream, error) {
	if req.URL == nil {
		return nil, nil, broker.ErrDenied
	}
	q := broker.NetRequest{
		Client: broker.DocID(netload.ClientFrom(ctx)), URL: req.URL.String(), Method: req.Method,
		Header: req.Header, Body: req.Body, Dest: req.Dest, Redirect: req.Redirect,
		Mode: "no-cors", Credentials: credentials(req.Credentials),
	}
	// secfetch (inside this process) marks each hop with its request
	// mode, and with "Origin: null" once a redirect tainted the origin.
	// The browser decides from the document what the request may read:
	// these only tell it what the page asked for.
	switch m := req.Header.Get("Sec-Fetch-Mode"); m {
	case "cors", "same-origin":
		q.Mode = m
	}
	q.TaintedOrigin = req.Header.Get("Origin") == "null"
	// CSP upgrade-insecure-requests (the engine's UpgradeHTTP: a func,
	// which cannot cross). HTTPS-Only for navigations is the browser's.
	q.UpgradeInsecure = req.UpgradeHTTP != nil
	if q.Client == 0 && req.Dest != netload.DestDocument {
		// A document with no ID of its own (opaque: data:,
		// about:blank) under a local top-level document: that
		// document's opaque record. Never a network document's.
		n.t.mu.Lock()
		if n.t.topLocal {
			q.Client = broker.DocID(n.t.top)
		}
		n.t.mu.Unlock()
	}
	switch req.Dest {
	case netload.DestDocument:
		q.Mode = "navigate"
		q.Reload = req.Cache == netload.CacheNoCache
		q.FormSubmit = req.FormSubmit
		n.t.mu.Lock()
		if req.Initiator == nil {
			// The browser's navigation: its token is for this exact URL
			// (a navigation cancelled by a newer one must not take the
			// newer one's token).
			q.Client = 0
			for i, nt := range n.t.navTokens {
				if nt.url == q.URL {
					q.NavToken = nt.tok
					n.t.navTokens = append(n.t.navTokens[:i], n.t.navTokens[i+1:]...)
					break
				}
			}
			if q.NavToken == 0 {
				// No token: a history navigation (back, forward,
				// reload) the page's session history chose. It goes
				// with the current document's authority, as a link it
				// follows would (none before the first document).
				q.Client = broker.DocID(n.t.top)
			}
		} else if q.Client == 0 {
			// Started by the page: the browser builds it with the
			// starting document's authority. Without the document's ID
			// in the context, the current top-level document.
			q.Client = broker.DocID(n.t.top)
		}
		n.t.mu.Unlock()
	case netload.DestIframe:
		q.Mode, q.FrameParent = "navigate", q.Client
		q.Replaces = broker.DocID(netload.ReplacesFrom(ctx))
	}
	if len(q.Body) > proto.InlineBody {
		id, err := n.t.sendBody(ctx, q.Body) // upload.go
		if err != nil {
			return nil, nil, err
		}
		q.Body, q.Upload = nil, id
	}
	payload := proto.EncodeRequest(q)
	if payload == nil {
		return nil, nil, broker.ErrDenied
	}
	ctx, cancel := context.WithCancel(ctx)
	_, body, err := n.t.mux.CallStream(ctx, proto.KFetch, payload)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if body == nil {
		cancel()
		return nil, nil, errors.New("tab: fetch without a response")
	}
	var h [4]byte
	if _, err := io.ReadFull(body, h[:]); err != nil {
		body.Close()
		cancel()
		return nil, nil, proto.DecodeNetError(err) // its kind picks the error page
	}
	hl := binary.LittleEndian.Uint32(h[:])
	withPerms := hl&proto.HeadWithPerms != 0
	hl &^= proto.HeadWithPerms
	if hl > proto.MaxHeadBytes {
		body.Close()
		cancel()
		return nil, nil, proto.ErrBad
	}
	hb := make([]byte, hl)
	if _, err := io.ReadFull(body, hb); err != nil {
		body.Close()
		cancel()
		return nil, nil, err
	}
	resp, complete, err := proto.DecodeHead(hb)
	if err != nil {
		body.Close()
		cancel()
		return nil, nil, err
	}
	if withPerms {
		// The new document's permission decisions, applied before the
		// engine gets it (its scripts may read them at once).
		if _, err := io.ReadFull(body, h[:]); err != nil {
			body.Close()
			cancel()
			return nil, nil, err
		}
		pl := binary.LittleEndian.Uint32(h[:])
		if pl > proto.MaxPermState {
			body.Close()
			cancel()
			return nil, nil, proto.ErrBad
		}
		pb := make([]byte, pl)
		if _, err := io.ReadFull(body, pb); err != nil {
			body.Close()
			cancel()
			return nil, nil, err
		}
		st, err := proto.DecodePermState(pb)
		if err != nil {
			body.Close()
			cancel()
			return nil, nil, err
		}
		n.t.permState(st)
	}
	if req.Dest == netload.DestDocument && resp.Client != 0 {
		n.t.mu.Lock()
		n.t.top, n.t.topLocal = resp.Client, false
		n.t.mu.Unlock()
	}
	limit := req.MaxBodySize
	if limit <= 0 {
		limit = netload.DefaultMaxBodySize
	}
	s := netload.NewRemoteStream(body, limit, cancel)
	if !complete {
		return resp, s, nil
	}
	defer s.Close()
	all, err := s.ReadAll()
	if err != nil {
		return nil, nil, err
	}
	resp.Body = all
	return resp, nil, nil
}

func credentials(c netload.CredentialsMode) string {
	switch c {
	case netload.CredentialsOmit:
		return "omit"
	case netload.CredentialsSameOrigin:
		return "same-origin"
	}
	return "include"
}

// opaqueClient asks the browser for an opaque record of a document the
// engine made opaque (engine.Config.OpaqueClient). A frame of a local
// top-level document (data:, about:blank: no ID in the engine) goes
// under that document's record.
func (t *tab) opaqueClient(parent, id uint64, sandbox bool, u string) uint64 {
	if parent == 0 && id == 0 {
		t.mu.Lock()
		if t.topLocal {
			parent = t.top
		}
		t.mu.Unlock()
		if parent == 0 {
			return 0
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, err := t.mux.Call(ctx, proto.KOpaqueClient, proto.OpaqueClient{Parent: parent, ID: id, Sandbox: sandbox, URL: u}.Encode())
	if err != nil {
		return 0
	}
	r := wire.NewReader(v.Payload)
	c := r.U64()
	if r.Done() != nil {
		return 0
	}
	return c
}
