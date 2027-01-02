package ui

// A tab's page in a sandboxed tab process (tabproc/host;
// docs/tab-isolation.md), behind BROWSER_TAB_PROCESS=1 on Linux and
// Windows while it is incomplete. It gets the hooks an in-process page
// would (tabPageConfig) and drives them from the tab's messages; what it
// does not support yet is in remotepage_stubs.go.
//
// The tab is not trusted: the address bar shows the URL the tab reports
// only within the origin of the document the browser committed for it
// (a same-document change: pushState, a fragment), else the committed
// URL itself.

import (
	"context"
	"fmt"
	"image"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"browser/a11y"
	"browser/engine"
	"browser/internal/ddgsearch"
	"browser/internal/i18n"
	"browser/internal/origin"
	"browser/internal/widgetid"
	"browser/netload"
	"browser/platform"
	"browser/platform/sandbox"
	"browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// remoteTabsEnabled: new tabs run in sandboxed tab processes (on: the
// -tab-process flag, Config.TabProcesses; or BROWSER_TAB_PROCESS=1).
func remoteTabsEnabled(on bool) bool {
	return tabProcessBuild && (on || os.Getenv("BROWSER_TAB_PROCESS") == "1")
}

// remoteTabNames: tab processes show their site as their name (Linux;
// on: the -tab-process-names flag, Config.TabProcessNames; or
// BROWSER_TAB_PROCESS_NAMES=1).
func remoteTabNames(on bool) bool {
	return runtime.GOOS == "linux" && (on || os.Getenv("BROWSER_TAB_PROCESS_NAMES") == "1")
}

// navRevert is how long the address bar keeps a URL the user asked for
// while the tab commits no new document: then it shows the committed
// one again (a compromised tab could otherwise ignore the navigation
// and leave its page under the address the user typed).
var navRevert = 15 * time.Second // a variable for tests

type remotePage struct {
	sessionStorage *host.SessionStorage
	miscQueue      chan remoteMisc
	navMu          sync.Mutex
	policyURL      string
	strictHardware bool
	axMirror       *a11y.Mirror // under mu
	sheet          remoteSheet  // remotepage_textinput.go
	// mediaMu orders media session reports with the crash's "none"
	// (remotepage_media.go): a report that passed its check is queued
	// before the crash's.
	mediaMu sync.Mutex
	// audibleMu orders the audible reports (remotepage_audio.go);
	// audibleOn is the last one the UI got.
	audibleMu sync.Mutex
	audibleOn bool
	// mute is the tab mute, shared with each tab process (host.Options.Mute).
	mute     atomic.Bool
	widget   widgetid.ID         // fixed for the lifetime of this page
	permStop func()              // ends engine.WatchPermissions
	capture  engine.CaptureState // the tab's open devices (remotepage_capture.go), under mu
	cfg      engine.Config
	names    bool // name the tab process after its site (remoteTabNames)
	// Called only for a browser navigation, never a tab's claim/request.
	internalNavigate func(string)

	mu       sync.Mutex
	addrMu   sync.Mutex // the UI's address and security updates, in order
	tab      *host.Tab
	st       proto.State
	shownURL string
	shownSec engine.PageSecurity   // with shownURL: a reload's certificate error must drop the padlock
	hist     []engine.SessionEntry // the tab's session history as last reported (remotepage_hist.go)
	disp     proto.Display         // display preferences (remotepage_display.go)
	desktop  bool
	caret    bool // caret browsing (remotepage_display.go)
	histCur  int
	visible  bool
	blurred  bool // the last window focus sent to the page: every new tab process gets it
	closed   bool
	w, h     int
	zoom     float64
	crashed  *image.RGBA // the last frame, dimmed, once the tab process ended
	crashURL string      // the last committed URL then (host.Exit.URL)

	// Local claims only remove trust, until the next broker commit.
	localURL         string
	dialogRecent     []time.Time
	dialogSuppressed bool
	dialogCount      int // since the last commit

	// A navigation the browser asked for: the committed URL then, and
	// a generation for its revert timer.
	navTimer   *time.Timer
	navPending bool
	navFrom    string
	navGen     uint64
	closing    chan struct{} // closed by Close (closedCh)
	auth       remoteAuth    // remotepage_auth.go

	// Each start numbers its tab process: an exit is the current
	// process's only if its number is tabGen (an exit before the
	// process was installed waits in early).
	tabGen, startGen uint64
	// menus: the context menus shown, by the UI's IDs (remotepage_menu.go);
	// selShown: a touch selection of the page is shown.
	menus    map[uint64]remoteMenu
	selShown bool
	// selMu orders the selection reports with endMenus (taken before mu).
	selMu    sync.Mutex
	early    *earlyExit
	resizing bool // a goroutine is sending the latest size
}

type earlyExit struct {
	gen uint64
	e   host.Exit
}

// newRemotePage starts a page in a tab process, muted if muted (the
// tab's mute, in effect before the process plays anything). If the
// process cannot start, the page says so (the user asked for sandboxed
// tabs: it does not quietly run in this process); Reload tries again.
func newRemotePage(cfg engine.Config, names, muted bool) (*remotePage, error) {
	return newBoundRemotePage(cfg, names, muted, "")
}

func newBoundRemotePage(cfg engine.Config, names, muted bool, id widgetid.ID) (*remotePage, error) {
	return newBoundRemotePageWithSession(cfg, names, muted, id, nil)
}

func newBoundRemotePageWithSession(cfg engine.Config, names, muted bool, id widgetid.ID, session *host.SessionStorage) (*remotePage, error) {
	if session == nil {
		session = new(host.SessionStorage)
	}
	p := &remotePage{sessionStorage: session, widget: id, cfg: cfg, names: names, w: cfg.Width, h: cfg.Height, zoom: cfg.DPR, visible: true, blurred: cfg.WindowBlurred}
	p.disp = displayOf(cfg) // remotepage_display.go
	if p.zoom == 0 {
		p.zoom = 1
	}
	p.mute.Store(muted)
	if err := p.start(); err != nil {
		p.failed(err)
		return p, err
	}
	return p, nil
}

// failed shows that the tab process could not start.
func (p *remotePage) failed(err error) {
	img := image.NewRGBA(image.Rect(0, 0, max(p.w, 1), max(p.h, 1)))
	for i := range img.Pix {
		img.Pix[i] = 0xf0
	}
	p.mu.Lock()
	p.crashed = img
	p.mu.Unlock()
	c := p.cfg
	if c.OnLoading != nil {
		c.OnLoading(false)
	}
	if c.OnTitle != nil {
		c.OnTitle(i18n.T("tabproc.start_failed", "The sandboxed tab could not start. Reload to try again.") + " (" + engine.TerminalSafe(err.Error()) + ")")
	}
	if c.OnFrame != nil {
		c.OnFrame(img, img.Rect)
	}
}

func (p *remotePage) start() error {
	if level, why := tabSandbox(); level == sandbox.None {
		return fmt.Errorf("sandbox unavailable: %s", why)
	}
	p.mu.Lock()
	if p.permStop == nil && !p.closed {
		p.permStop = engine.WatchPermissions(p.permissionsChanged) // remotepage_perm.go
	}
	p.startGen++
	gen := p.startGen
	p.mu.Unlock()
	p.audibleReset()    // whatever an earlier process reported
	disp := p.display() // remotepage_display.go
	p.mu.Lock()
	policyURL, strictHardware := p.policyURL, p.strictHardware
	p.mu.Unlock()
	t, err := host.Start(host.Options{SessionStorage: p.sessionStorage, InitialURL: policyURL, StrictHardware: strictHardware, OnPolicyNavigation: func(u string, o *host.Opener, opaque bool) {
		p.mu.Lock()
		valid := p.tabGen == gen && !p.closed
		p.mu.Unlock()
		if valid {
			var from *openerRef
			if o != nil {
				from = &openerRef{opener: *o}
			}
			go func() {
				if opaque {
					p.navMu.Lock()
					defer p.navMu.Unlock()
					p.restartWithPolicy(u, from, true)
				} else {
					p.navigate(u, from, "")
				}
			}()
		}
	}, OnContentBlocked: p.cfg.OnContentBlocked, OnPrivacyState: func(s proto.PrivacyState) {
		if p.cfg.OnScriptsBlocked != nil {
			p.cfg.OnScriptsBlocked(s.Scripts)
		}
	}, SiteJSTier: p.cfg.SiteJSTier, OnReloadNotice: p.cfg.OnReloadNotice, Profile: p.cfg.Profile, Widget: p.widget, WidgetProfile: p.cfg.Profile, SearchEndpoint: engine.SearchEndpoint, W: p.w, H: p.h, DPR: p.zoom, Scripting: p.cfg.ScriptingEnabled, Loader: p.cfg.Loader, MaxTouchPoints: p.cfg.MaxTouchPoints,
		MobileViewport: p.cfg.MobileViewport, PhoneUI: p.cfg.PhoneUI,
		ProcessNames: p.names, Require: tabSandboxLevel(), ExactLevel: true, Sandbox: p.cfg.Sandbox,
		UpgradeHTTP: p.upgradeHTTP, AllowInsecureHTTP: p.allowInsecureHTTP, // HTTPS-Only (remotepage_ui.go)
		ConfirmProceed:       p.confirmProceed, // proceed.go
		OnChooseFiles:        p.chooseFiles,    // remotepage_files.go
		OnAccessibilityFocus: p.cfg.OnAccessibilityFocus,
		OnPrint:              p.cfg.OnPrint,
		OnFavicon:            p.onFavicon,
		OnSessionHistory: func(es []proto.RestoreEntry, cur int) {
			entries := make([]engine.SessionEntry, len(es))
			for i, e := range es {
				entries[i] = engine.SessionEntry{URL: e.URL, Title: e.Title, Post: e.Post}
			}
			p.mu.Lock()
			p.hist, p.histCur = entries, cur
			p.mu.Unlock()
		},
		OnTextInputState: p.textInputState, OnCaretRect: p.caretRect, // remotepage_textinput.go
		OnSelectSheet: p.selectSheetFn(), OnPickerSheet: p.pickerSheetFn(), // remotepage_textinput.go
		Display:   disp,
		Clipboard: p.cfg.Clipboard, ClipboardRead: p.clipboardReadAllowed,
		OnPermission: p.permission, PermState: p.permState, // remotepage_perm.go
		OnNotify: p.notify, OnNotifyClose: p.notifyClose,
		Location: p.cfg.Location, LocationDecision: p.locationDecision, Coarsen: p.coarsen,
		Capture: systemCapture{}, CaptureDecision: p.captureDecision, OnCapturePrompt: p.capturePrompt, OnCaptureState: p.onCaptureState,
		OnPointerLock: p.cfg.OnPointerLock, OnFullscreen: p.cfg.OnFullscreen,
		Mute: &p.mute, OnAudible: func(on bool) { p.audible(gen, on) }, AutoplayMode: p.autoplayMode, // remotepage_audio.go
		OnMediaSession:   func(s host.MediaSession) { p.mediaSession(gen, s) },                  // remotepage_media.go
		OnContextMenu:    func(m proto.ContextMenu, o host.Opener) { p.contextMenu(gen, m, o) }, // remotepage_menu.go
		OnTouchSelection: func(s proto.TouchSelection) { p.touchSelection(gen, s) },
		OnFrame: func(img *image.RGBA, dirty image.Rectangle) {
			if p.cfg.OnFrame != nil {
				p.cfg.OnFrame(img, dirty)
			}
		},
		OnState: p.onState, OnFind: p.onFind, OnExit: func(e host.Exit) { p.onExit(gen, e) },
		OnDialog: p.onDialog, OnOpenTab: p.onOpenTab, OnDownload: p.onDownload, // remotepage_ui.go
		Credentials: p.cfg, UserAgent: p.cfg.UserAgent, Spell: p.cfg.Spell,
		OnAuth:   p.onAuth, // remotepage_auth.go
		OnCommit: p.onCommit,
	})
	if err != nil {
		p.audibleReset() // what it played before it failed
		return err
	}
	p.mu.Lock()
	if p.closed {
		// Closed while the process started: nothing will use it.
		p.mu.Unlock()
		t.Close()
		return nil
	}
	p.tab, p.crashed, p.st, p.tabGen = t, nil, proto.State{}, gen
	t.SetAccessibility(p.axMirror)
	if d := p.disp; !equalDisplay(d, disp) {
		go t.SetDisplay(d) // changed while the process started
	}
	if p.caret {
		go t.Command(proto.Command{Op: proto.CmdCaretBrowsing, N: 1}) // a new process starts without it
	}
	if p.desktop {
		t.Command(proto.Command{Op: proto.CmdDesktopSite, N: 1})
	}
	p.sendScreen(t)
	visible, blurred := p.visible, p.blurred
	early := p.early
	if early != nil && early.gen == gen {
		p.early = nil
	} else {
		early = nil
	}
	p.mu.Unlock()
	if early != nil {
		p.onExit(gen, early.e) // it ended before it was installed
		return nil
	}
	if !visible {
		t.SetVisible(false)
	}
	if blurred {
		t.SendInput(platform.FocusEvent{Focused: false})
	}
	return nil
}

func (p *remotePage) current() *host.Tab {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tab
}

// trustedURL is what the address bar may show for the URL the tab
// claims: the claim only within the origin of the document the browser
// committed for it, else that document's URL; never with credentials
// (an origin ignores them, and a long user part would push the real
// host out of view).
func trustedURL(t *host.Tab, claimed string) string { return shownTabURL(t.URL(), claimed) }

func committedBlobURL(committed, claimed string) string {
	if !strings.HasPrefix(committed, "blob:") {
		return ""
	}
	if claimed == "" {
		return committed
	}
	if strings.SplitN(committed, "#", 2)[0] == strings.SplitN(claimed, "#", 2)[0] {
		return claimed
	}
	return ""
}
func shownTabURL(committed, claimed string) string {
	if u := committedBlobURL(committed, claimed); u != "" {
		return u
	}
	// Local claims may remove trust, but never name an origin or an
	// internal browser page. Blob origins belong to the untrusted claim.
	if local := remoteLocalURL(claimed); local != "" {
		return local
	}
	ku, err := url.Parse(committed)
	if err != nil || committed == "" {
		return ""
	}
	ku.User = nil
	// The source of the committed document, as the tab says it shows:
	// only of exactly that URL (its record is opaque, so no padlock).
	if strings.HasPrefix(claimed, "view-source:") && strings.TrimPrefix(claimed, "view-source:") == committed {
		return "view-source:" + ku.String()
	}
	// Only a plain URL of the committed document's scheme and host: not
	// a URL with one inside (blob:https://...), whose origin is the
	// inner URL's.
	cu, err := url.Parse(claimed)
	if err != nil || cu.Opaque != "" || cu.Scheme != ku.Scheme || ku.Opaque != "" ||
		origin.FromURL(ku).IsOpaque() || !origin.FromURL(cu).SameOrigin(origin.FromURL(ku)) {
		return ku.String()
	}
	cu.User = nil
	return cu.String()
}

// internalURL: an about: page other than blank, srcdoc and search (the
// tab process builds search results: tabproc/host/search.go), in any
// spelling (about:BLANK, about://blank).
func internalURL(raw string) bool {
	name, ok := aboutPageName(raw)
	return ok && name != "blank" && name != "srcdoc" && name != "search"
}

// searchPageURL: about:search, which the browser starts (a search from
// an internal page goes without the page's authority).
func searchPageURL(raw string) bool {
	name, ok := aboutPageName(raw)
	return ok && name == "search"
}

func aboutPageName(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "about") {
		return "", false
	}
	name := u.Opaque
	if name == "" {
		name = u.Host
	}
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	return strings.ToLower(strings.TrimLeft(name, "/")), true
}

// remoteLocalURL reduces local documents to an opaque address.
func remoteLocalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "data":
		return "data:"
	case "blob", "about":
		return "about:blank"
	}
	return ""
}

func (p *remotePage) onState(st proto.State) {
	p.mu.Lock()
	old, t := p.st, p.tab
	p.st = st
	p.mu.Unlock()
	c := p.cfg
	if (st.ReaderAvailable != old.ReaderAvailable || st.ReaderActive != old.ReaderActive) && c.OnReader != nil {
		c.OnReader(engine.ReaderState{Available: st.ReaderAvailable, Active: st.ReaderActive})
	}
	if (st.PDF != old.PDF || st.PDFZoom != old.PDFZoom) && c.OnPDFZoom != nil {
		c.OnPDFZoom(st.PDFZoom, st.PDF)
	}
	if st.Title != old.Title && c.OnTitle != nil {
		c.OnTitle(st.Title)
	}
	if t != nil {
		force := false
		p.mu.Lock()
		if p.navPending {
			if t.URL() != p.navFrom {
				p.navPending = false // a new document committed
			} else if old.Loading && !st.Loading {
				p.navPending, force = false, true // the navigation ended without one
			}
		}
		p.mu.Unlock()
		p.showURL(t, st.URL, force)
	}
	if st.Loading != old.Loading && c.OnLoading != nil {
		c.OnLoading(st.Loading)
	}
	if (st.CanBack != old.CanBack || st.CanForward != old.CanForward) && c.OnHistory != nil {
		c.OnHistory(st.CanBack, st.CanForward)
	}
	if st.Status != old.Status && c.OnStatus != nil {
		c.OnStatus(st.Status)
	}
	if st.Cursor != old.Cursor && c.OnCursor != nil {
		c.OnCursor(platform.Cursor(st.Cursor))
	}
}

// clipboardReadAllowed: the profile lets the committed top-level origin
// read the clipboard (navigator.clipboard.readText; host/clipboard.go
// asks only for reads without a paste shortcut), while the tab is shown.
func (p *remotePage) clipboardReadAllowed() bool {
	t := p.current()
	p.mu.Lock()
	visible := p.visible
	p.mu.Unlock()
	if t == nil || !visible || p.cfg.Profile == nil {
		return false
	}
	u, opaque := t.Committed()
	pu, err := url.Parse(u)
	if opaque || err != nil || !netload.IsPotentiallyTrustworthy(pu) {
		return false
	}
	return engine.ClipboardReadDecision(p.prefs(), origin.FromURL(pu).Serialize()) == profile.ToggleAllow
}

// onFavicon is host.Options.OnFavicon: the tab's icon for the document the
// broker committed (u is that document's URL from the broker's record), as
// the engine's OnFavicon delivers a page's own.
func (p *remotePage) onFavicon(u string, img image.Image) {
	if p.cfg.OnRemoteFavicon != nil {
		p.cfg.OnRemoteFavicon(u, img)
	}
}

// onCommit: the browser recorded a new top-level document; the address
// bar follows it now, even if the tab never reports its state.
func (p *remotePage) onCommit() {
	t := p.current()
	if t == nil {
		return
	}
	p.mu.Lock()
	p.localURL = ""
	p.dialogSuppressed, p.dialogCount = false, 0
	claimed := ""        // the broker commit supersedes an earlier local claim
	p.navPending = false // a document committed: nothing to revert
	p.mu.Unlock()
	p.showURL(t, claimed, true)
}

// showURL reports the URL the address bar may show for the tab's
// claim, if it changed or force (to replace what the UI showed for a
// navigation that did not commit).
func (p *remotePage) showURL(t *host.Tab, claimed string, force bool) {
	p.addrMu.Lock()
	defer p.addrMu.Unlock()
	committed, opaque := t.Committed() // read in turn
	if fu, _, failed := t.Failed(); failed && claimed == fu {
		// the error page of the browser's own failed navigation
		// (showAddressLocked), whatever the document before it was
	} else if opaque && remoteLocalURL(claimed) == "" && claimed != "view-source:"+committed {
		// An opaque document speaks for no origin: of its claims only
		// the local ones (less trust) and its exact source view.
		claimed = committed
	}
	search := ""
	if s := searchClaim(claimed); s != "" && t.OnSearchPage() {
		// The search page the browser committed (its own links and
		// search box keep it there): its terms, never another page.
		search = s
	}
	p.showAddressLocked(committed, claimed, search, force)
}

// searchClaim is an about:search claim rebuilt from its terms, "" for
// another URL.
func searchClaim(claimed string) string {
	if !searchPageURL(claimed) {
		return ""
	}
	u, err := url.Parse(claimed)
	if err != nil {
		return ""
	}
	q, off := ddgsearch.Query(u)
	if q == "" {
		return "about:search"
	}
	v := url.Values{"q": {q}}
	if off != "" {
		v.Set("s", off)
	}
	return "about:search?" + v.Encode()
}

func (p *remotePage) showAddress(committed, claimed string, force bool) {
	p.addrMu.Lock()
	defer p.addrMu.Unlock()
	p.showAddressLocked(committed, claimed, "", force)
}

// showAddressLocked: p.addrMu is held, so the address and security
// state the UI gets are one pair, never interleaved with another's.
// search is the about:search URL to show (searchClaim), if the tab is
// on the browser's search page.
func (p *remotePage) showAddressLocked(committed, claimed, search string, force bool) {
	u := shownTabURL(committed, claimed)
	var sec engine.PageSecurity
	failed := false
	if t := p.current(); t != nil && claimed != "" {
		// The error page of a top-level navigation the browser itself
		// saw fail (its broker's record, not the tab's word): that URL,
		// without a padlock ("Not secure" for a certificate error), as
		// in one process. Not the previous page's URL and padlock.
		if fu, tls, ok := t.Failed(); ok && claimed == fu {
			u = stripURLUserinfo(fu)
			sec = engine.PageSecurity{ErrorPage: true, CertError: tls}
			failed = true
		}
	}
	p.mu.Lock()
	if committedBlobURL(committed, claimed) != "" {
		p.localURL = ""
	} else if search != "" {
		p.localURL = search
	} else if local := remoteLocalURL(claimed); local != "" {
		p.localURL = local
	}
	if failed {
		p.localURL = "" // the error page replaced the local document
	} else if p.localURL != "" {
		u = p.localURL
	}
	changed := u != p.shownURL || sec != p.shownSec || force
	p.shownURL, p.shownSec = u, sec
	p.mu.Unlock()
	if !changed {
		return
	}
	if c := p.cfg; c.OnSecurity != nil {
		c.OnSecurity(u, sec)
	}
	if c := p.cfg; c.OnURL != nil {
		c.OnURL(u)
	}
}

// navStarted notes a navigation the browser asked for: if no document
// commits within navRevert (or the tab says it stopped loading), the
// address bar goes back to the committed URL.
func (p *remotePage) navStarted(t *host.Tab) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if p.navTimer != nil {
		p.navTimer.Stop()
	}
	p.navPending, p.navFrom = true, t.URL()
	p.navGen++
	gen := p.navGen
	p.navTimer = time.AfterFunc(navRevert, func() {
		p.mu.Lock()
		revert := !p.closed && p.navPending && p.navGen == gen && p.tab == t && t.URL() == p.navFrom
		if revert {
			p.navPending = false
		}
		claimed := p.st.URL
		p.mu.Unlock()
		if revert {
			p.showURL(t, claimed, true)
		}
	})
	p.mu.Unlock()
}

func (p *remotePage) onFind(f proto.FindResult) {
	if p.cfg.OnFind != nil {
		p.cfg.OnFind(engine.FindResult{Query: f.Query, Active: int(f.Active), Total: int(f.Total), Final: f.Final, Capped: f.Capped})
	}
}

// onExit: the tab process ended (not through Close). The page keeps its
// last frame, dimmed, with the engine's crash message as its title;
// Reload starts a new tab process on the last committed URL.
func (p *remotePage) onExit(gen uint64, e host.Exit) {
	p.mu.Lock()
	if gen != p.tabGen || p.closed {
		if gen > p.tabGen {
			p.early = &earlyExit{gen, e}
		}
		p.mu.Unlock()
		return // an earlier process's, or not installed yet
	}
	t := p.tab
	p.mu.Unlock()
	var dim *image.RGBA
	if t != nil {
		t.ReadFrame(func(img *image.RGBA, _ image.Rectangle) {
			dim = image.NewRGBA(img.Rect)
			copy(dim.Pix, img.Pix)
		})
	}
	if dim == nil {
		dim = image.NewRGBA(image.Rect(0, 0, max(p.w, 1), max(p.h, 1)))
	}
	for i := 3; i < len(dim.Pix); i += 4 {
		dim.Pix[i-3], dim.Pix[i-2], dim.Pix[i-1] = dim.Pix[i-3]/3+120, dim.Pix[i-2]/3+120, dim.Pix[i-1]/3+120
	}
	p.mu.Lock()
	if gen != p.tabGen || p.closed {
		p.mu.Unlock()
		return // restarted or closed meanwhile
	}
	p.crashed, p.crashURL = dim, e.URL
	p.mu.Unlock()
	p.endMenus()     // remotepage_menu.go
	p.audibleReset() // remotepage_audio.go
	c := p.cfg
	if c.OnMediaSession != nil {
		p.mediaMu.Lock()
		c.OnMediaSession(engine.MediaSession{State: "none"}) // the OS controls go with the process
		p.mediaMu.Unlock()
	}
	if c.OnLoading != nil {
		c.OnLoading(false)
	}
	if c.OnTitle != nil {
		c.OnTitle(engine.ErrPageCrashed.Error())
	}
	if c.OnFrame != nil {
		c.OnFrame(dim, dim.Rect)
	}
}

func (p *remotePage) isCrashed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.crashed != nil
}

func (p *remotePage) Close() {
	p.mu.Lock()
	t := p.tab
	p.closed = true
	if p.navTimer != nil {
		p.navTimer.Stop()
		p.navTimer = nil
	}
	if p.permStop != nil {
		p.permStop()
	}
	if p.closing != nil {
		select {
		case <-p.closing:
		default:
			close(p.closing)
		}
	}
	p.mu.Unlock()
	if t != nil {
		t.Close()
	}
	p.endMenus()
	p.audibleReset() // as an engine page's close
}

func (p *remotePage) Navigate(u string) {
	// This entry point is browser-owned. The sandboxed engine cannot
	// release the browser's first-run gate when it loads the page.
	if engine.FirstRunHeldNow() {
		if target, err := netload.ParseURL(u); err == nil && (target.Scheme == "http" || target.Scheme == "https") {
			engine.FirstRunUserNavigated()
		}
	}
	p.navigate(u, nil, "")
}

// NavigateFrom is a navigation a page started (a link it opened in a
// new tab): with the opener's authority (host.Opener, from the
// browser's records of the opener's tab), never the browser's own.
func (p *remotePage) NavigateFrom(rawURL, initiator string) {
	o := openerRef{opener: host.OpenerFromURL(initiator)} // set by an engine page of this process
	p.navigate(rawURL, &o, "")
}

// NavigateNewTab starts a tab a page opened (openTabFromPage). A
// window.open opener does not cross processes: the popup link is
// discarded (the opener's proxy reads closed), as with noopener.
func (p *remotePage) NavigateNewTab(r engine.NewTabRequest) {
	r.Popup.Discard()
	o := openerOf(r) // remotepage_ui.go
	p.navigate(r.URL, &o, "")
}

func pageWidget(raw string) widgetid.ID {
	u, err := netload.ParseURL(raw)
	if err != nil || u.Scheme != widgetid.Scheme {
		return ""
	}
	id, _ := widgetid.Parse(u.Host)
	return id
}

func (p *remotePage) navigate(u string, from *openerRef, _ string) {
	p.navMu.Lock()
	defer p.navMu.Unlock()
	p.auth.userNavigated()
	if from == nil && p.internalNavigate != nil && (internalURL(u) || p.widget != pageWidget(u)) {
		p.internalNavigate(u)
		return
	}
	if t := p.current(); t != nil && t.HardwareCapsFor(u) != t.HardwarePolicy() {
		p.mu.Lock()
		p.policyURL = u
		p.mu.Unlock()
		p.restart(u, from)
		return
	}
	if p.isCrashed() {
		p.mu.Lock()
		p.policyURL = u
		p.mu.Unlock()
		p.restart(u, from)
		return
	}
	if t := p.current(); t != nil {
		p.navTo(t, u, from)
	}
}

func (p *remotePage) navTo(t *host.Tab, u string, from *openerRef) {
	p.navStarted(t)
	p.pendingURL(t, u)
	var err error
	if from != nil {
		err = t.NavigateFrom(u, from.opener, from.refPolicy)
	} else {
		err = t.Navigate(u)
	}
	if err != nil {
		p.mu.Lock()
		p.navPending = false
		p.mu.Unlock()
		p.showURL(t, "", true)
	}
}

// pendingURL pairs the address with the document still on screen, as
// engine.notifyURL does for browser navigations.
func (p *remotePage) pendingURL(t *host.Tab, raw string) {
	p.addrMu.Lock()
	defer p.addrMu.Unlock()
	p.pendingAddressLocked(t.URL(), raw)
}

func (p *remotePage) pendingAddress(fallback, raw string) {
	p.addrMu.Lock()
	defer p.addrMu.Unlock()
	p.pendingAddressLocked(fallback, raw)
}

func (p *remotePage) pendingAddressLocked(fallback, raw string) {
	u := stripURLUserinfo(raw)
	p.mu.Lock()
	committed := p.shownURL
	p.mu.Unlock()
	if committed == "" {
		committed = fallback
	}
	if p.cfg.OnSecurity != nil {
		p.cfg.OnSecurity(u, engine.PageSecurity{Pending: true, Committed: engine.CommittedDoc{URL: committed}})
	}
	if p.cfg.OnURL != nil {
		p.cfg.OnURL(u)
	}
}

func (p *remotePage) NavigateRestore(rawURL string, scrollX, scrollY float64) {
	p.RestoreHistoryAt([]engine.SessionEntry{{URL: rawURL}}, 0, scrollX, scrollY)
}

// RestoreHistoryAt restores a session history (session restore,
// reopening a closed tab): in the tab process when the current entry is
// a web page (back and forward then offer the others); else, or if the
// tab cannot take it, the current entry alone, as a navigation (internal
// pages show in the browser). Never a blank tab.
func (p *remotePage) RestoreHistoryAt(entries []engine.SessionEntry, current int, scrollX, scrollY float64) {
	if current < 0 || current >= len(entries) {
		return
	}
	u := entries[current].URL
	if t := p.current(); t != nil && !p.isCrashed() && !internalURL(u) && p.widget == pageWidget(u) {
		es := make([]proto.RestoreEntry, len(entries))
		for i, e := range entries {
			es[i] = proto.RestoreEntry{URL: e.URL, Title: e.Title}
		}
		p.navStarted(t)
		p.pendingURL(t, u)
		if t.RestoreHistory(es, current, scrollX, scrollY) == nil {
			return
		}
		p.mu.Lock()
		p.navPending = false
		p.mu.Unlock()
	}
	p.Navigate(u)
}

func (p *remotePage) command(c proto.Command) {
	if t := p.current(); t != nil && !p.isCrashed() {
		// No pending address for history steps and reloads: the browser
		// does not know where they go (same-document steps commit
		// nothing); the next commit or report updates it.
		t.Command(c)
	}
}

func (p *remotePage) Back() { p.auth.userNavigated(); p.command(proto.Command{Op: proto.CmdBack}) }
func (p *remotePage) Forward() {
	p.auth.userNavigated()
	p.command(proto.Command{Op: proto.CmdForward})
}
func (p *remotePage) GoToOffset(delta int) {
	p.auth.userNavigated()
	p.command(proto.Command{Op: proto.CmdGoTo, N: int64(delta)})
}
func (p *remotePage) Stop() { p.command(proto.Command{Op: proto.CmdStop}) }

func (p *remotePage) Reload() {
	p.auth.userNavigated()
	p.mu.Lock()
	crashed, u := p.crashed != nil, p.crashURL
	p.mu.Unlock()
	if crashed {
		p.restart(u, nil)
		return
	}
	if t := p.current(); t != nil && t.CurrentHardwareRequirement() != t.HardwarePolicy() {
		p.navigate(t.NavigationURL(), nil, "")
		return
	}
	p.command(proto.Command{Op: proto.CmdReload})
}

func (p *remotePage) ReloadForSetting(reason engine.ReloadNoticeReason) {
	p.command(proto.Command{Op: proto.CmdReloadSetting, Str: string(reason)})
}

// restart replaces an ended tab process with a new one on u.
func (p *remotePage) restart(u string, from *openerRef) {
	p.restartWithPolicy(u, from, false)
}

func (p *remotePage) restartWithPolicy(u string, from *openerRef, strict bool) {
	p.mu.Lock()
	old, closed := p.tab, p.closed
	p.policyURL = u
	p.strictHardware = strict
	p.mu.Unlock()
	if closed {
		return
	}
	var history []proto.RestoreEntry
	current := -1
	if old != nil && u == old.URL() && from == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		if entries, cur, ok := old.SessionHistory(ctx); ok {
			history, current = entries, cur
		}
		cancel()
	}
	if old != nil {
		old.SetAccessibility(nil)
		// Invalidate callbacks before releasing the old process. At most one
		// process belongs to this page during a policy transition.
		p.mu.Lock()
		p.tabGen = 0
		p.mu.Unlock()
		old.Close()
	}
	p.endMenus()
	if err := p.start(); err != nil {
		p.failed(err)
		return
	}
	if t := p.current(); u != "" && t != nil {
		if current >= 0 && current < len(history) && t.RestoreHistory(history, current, 0, 0) == nil {
			return
		}
		p.navTo(t, u, from)
	}
}

func (p *remotePage) SendInput(ev platform.Event) {
	if f, ok := ev.(platform.FocusEvent); ok {
		p.mu.Lock()
		p.blurred = !f.Focused // also while crashed: a restart replays it
		p.mu.Unlock()
	}
	t := p.current()
	if t == nil || p.isCrashed() {
		return
	}
	if r, ok := ev.(platform.ResizeEvent); ok {
		// One resize at a time, to the latest size: a window being
		// dragged sends many.
		p.mu.Lock()
		p.w, p.h = r.W, r.H
		busy := p.resizing
		p.resizing = true
		p.mu.Unlock()
		if !busy {
			go p.resize(t)
		}
		return
	}
	t.SendInput(ev)
}

func (p *remotePage) resize(t *host.Tab) {
	w, h := 0, 0
	for {
		p.mu.Lock()
		if p.closed || p.tab != t || p.w == w && p.h == h {
			p.resizing = false
			p.mu.Unlock()
			return
		}
		w, h = p.w, p.h
		p.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Resize(ctx, w, h)
		cancel()
	}
}

func (p *remotePage) SetVisible(visible bool) {
	p.mu.Lock()
	if visible && !p.visible {
		p.st.LayoutPending = true
	}
	if !visible {
		p.st.LayoutPending = false
	}
	p.visible = visible
	t := p.tab
	p.mu.Unlock()
	if t != nil {
		t.SetVisible(visible)
	}
}

func (p *remotePage) ReadFrame(fn func(img *image.RGBA, changed image.Rectangle)) {
	p.mu.Lock()
	dim, t := p.crashed, p.tab
	p.mu.Unlock()
	if dim != nil {
		fn(dim, dim.Rect)
		return
	}
	if t != nil {
		t.ReadFrame(fn)
	}
}

func (p *remotePage) SetZoom(dpr float64) {
	if dpr < 0.25 || dpr > 8 {
		return
	}
	p.mu.Lock()
	p.zoom = dpr
	p.mu.Unlock()
	p.command(proto.Command{Op: proto.CmdZoom, F: dpr})
}

func (p *remotePage) Find(query string, opts engine.FindOptions) {
	var f uint8
	if opts.Backward {
		f |= proto.FindBackward
	}
	if opts.FindNext {
		f |= proto.FindNext
	}
	if opts.CaseSensitive {
		f |= proto.FindCase
	}
	p.command(proto.Command{Op: proto.CmdFind, Flags: f, Str: query})
}

func (p *remotePage) StopFind(selectActive bool) {
	var f uint8
	if selectActive {
		f = proto.FindSelect
	}
	p.command(proto.Command{Op: proto.CmdStopFind, Flags: f})
}

func (p *remotePage) TrimMemory(images bool) {
	if t := p.current(); t != nil {
		t.Trim(images)
	}
}

// Callbacks the UI waits for are answered asynchronously by the child.

func (p *remotePage) ConfirmClose(done func(ok bool)) {
	if t := p.current(); t != nil {
		t.ConfirmClose(done)
	} else {
		done(true)
	}
}

var _ Page = (*remotePage)(nil)

// Touch input (tabproc/host touch.go): raw touch events with the page's
// answers, taps, pans, flings, pinch and double-tap zoom; long press and
// the touch selection are in remotepage_menu.go.

func (p *remotePage) SendTouch(ev platform.TouchEvent, panning bool) <-chan engine.TouchAck {
	out := make(chan engine.TouchAck, 1)
	t := p.current()
	if t == nil || p.isCrashed() {
		out <- engine.TouchAck{Dropped: true}
		return out
	}
	in := t.SendTouch(ev, panning)
	go func() {
		a := <-in // always answered (host.Tab.SendTouch)
		out <- engine.TouchAck{Prevented: a.Prevented, Allow: engine.TouchAllow(a.Allow), Dropped: a.Dropped, PullRefresh: a.PullRefresh}
	}()
	return out
}

func (p *remotePage) Tap(x, y int, mods platform.Mods) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.Tap(x, y, mods)
	}
}

// TouchScroll is called from the fling goroutine too.
func (p *remotePage) TouchScroll(x, y int, dx, dy float64) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.TouchScroll(x, y, dx, dy)
	}
}

func (p *remotePage) HoldTouchScroll() func() {
	if t := p.current(); t != nil && !p.isCrashed() {
		return t.HoldTouchScroll()
	}
	return func() {}
}

// PageScale is the scale the tab last reported (1, 1, 1 before).
func (p *remotePage) PageScale() (scale, minScale, maxScale float64) {
	p.mu.Lock()
	st := p.st
	p.mu.Unlock()
	if st.MaxScale == 0 {
		return 1, 1, 1
	}
	return st.Scale, st.MinScale, st.MaxScale
}

func (p *remotePage) PinchZoom(scaleDelta, fx, fy float64) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.PinchZoom(scaleDelta, fx, fy)
	}
}

func (p *remotePage) PinchEnd() {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.PinchEnd()
	}
}

func (p *remotePage) DoubleTapZoom(x, y float64) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.DoubleTapZoom(x, y)
	}
}

func (p *remotePage) RefreshPasswordState() { p.command(proto.Command{Op: proto.CmdRefreshPassword}) }

// processMemory is the tab process's resident memory from the
// OS (tabbudget.go); false while no process runs or where the OS gives
// none.
func (p *remotePage) processMemory() (int64, bool) {
	p.mu.Lock()
	t := p.tab
	p.mu.Unlock()
	if t == nil {
		return 0, false
	}
	return t.ProcessMemory()
}
