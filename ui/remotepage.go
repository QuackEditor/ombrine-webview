package ui

// A tab's page in a sandboxed tab process (tabproc/host;
// docs/tab-isolation.md), behind BROWSER_TAB_PROCESS=1 on Linux while
// it is incomplete. It gets the hooks an in-process page would
// (tabPageConfig) and drives them from the tab's messages; what it does
// not support yet is in remotepage_stubs.go.
//
// The tab is not trusted: the address bar shows the URL the tab reports
// only within the origin of the document the browser committed for it
// (a same-document change: pushState, a fragment), else the committed
// URL itself.

import (
	"context"
	"image"
	"net/url"
	"os"
	"runtime"
	"sync"
	"time"

	"browser/engine"
	"browser/internal/origin"
	"browser/platform"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// remoteTabsEnabled: new tabs run in sandboxed tab processes.
func remoteTabsEnabled() bool {
	return runtime.GOOS == "linux" && os.Getenv("BROWSER_TAB_PROCESS") == "1"
}

type remotePage struct {
	cfg engine.Config

	mu       sync.Mutex
	tab      *host.Tab
	st       proto.State
	shownURL string
	visible  bool
	closed   bool
	w, h     int
	zoom     float64
	crashed  *image.RGBA // the last frame, dimmed, once the tab process ended
	crashURL string      // the last committed URL then (host.Exit.URL)
}

func newRemotePage(cfg engine.Config) (*remotePage, error) {
	p := &remotePage{cfg: cfg, w: cfg.Width, h: cfg.Height, zoom: cfg.DPR, visible: true}
	if p.zoom == 0 {
		p.zoom = 1
	}
	if err := p.start(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *remotePage) start() error {
	t, err := host.Start(host.Options{W: p.w, H: p.h, DPR: p.zoom, Scripting: p.cfg.ScriptingEnabled, Loader: p.cfg.Loader,
		OnFrame: func(img *image.RGBA, dirty image.Rectangle) {
			if p.cfg.OnFrame != nil {
				p.cfg.OnFrame(img, dirty)
			}
		},
		OnState: p.onState, OnFind: p.onFind, OnExit: p.onExit,
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.tab, p.crashed, p.st = t, nil, proto.State{}
	visible := p.visible
	p.mu.Unlock()
	if !visible {
		t.SetVisible(false)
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

func shownTabURL(committed, claimed string) string {
	ku, err := url.Parse(committed)
	if err != nil || committed == "" {
		return ""
	}
	ku.User = nil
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

func (p *remotePage) onState(st proto.State) {
	p.mu.Lock()
	old, t := p.st, p.tab
	p.st = st
	p.mu.Unlock()
	c := p.cfg
	if st.Title != old.Title && c.OnTitle != nil {
		c.OnTitle(st.Title)
	}
	if t != nil {
		u := trustedURL(t, st.URL)
		p.mu.Lock()
		changed := u != p.shownURL
		p.shownURL = u
		p.mu.Unlock()
		if changed {
			if c.OnSecurity != nil {
				c.OnSecurity(u, engine.PageSecurity{})
			}
			if c.OnURL != nil {
				c.OnURL(u)
			}
		}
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

func (p *remotePage) onFind(f proto.FindResult) {
	if p.cfg.OnFind != nil {
		p.cfg.OnFind(engine.FindResult{Query: f.Query, Active: int(f.Active), Total: int(f.Total), Final: f.Final, Capped: f.Capped})
	}
}

// onExit: the tab process ended (not through Close). The page keeps its
// last frame, dimmed, with the engine's crash message as its title;
// Reload starts a new tab process on the last committed URL.
func (p *remotePage) onExit(e host.Exit) {
	t := p.current()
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
	p.crashed, p.crashURL = dim, e.URL
	p.mu.Unlock()
	c := p.cfg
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
	p.mu.Unlock()
	if t != nil {
		t.Close()
	}
}

func (p *remotePage) Navigate(u string) {
	if p.isCrashed() {
		p.restart(u)
		return
	}
	if t := p.current(); t != nil {
		t.Navigate(u)
	}
}

// NavigateFrom is a navigation the UI starts on behalf of a page (the
// initiator's authority is not carried over to a tab process yet).
func (p *remotePage) NavigateFrom(rawURL, _ string) { p.Navigate(rawURL) }

func (p *remotePage) NavigateRestore(rawURL string, _, _ float64) { p.Navigate(rawURL) }

func (p *remotePage) command(c proto.Command) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.Command(c)
	}
}

func (p *remotePage) Back()    { p.command(proto.Command{Op: proto.CmdBack}) }
func (p *remotePage) Forward() { p.command(proto.Command{Op: proto.CmdForward}) }
func (p *remotePage) GoToOffset(delta int) {
	p.command(proto.Command{Op: proto.CmdGoTo, N: int64(delta)})
}
func (p *remotePage) Stop() { p.command(proto.Command{Op: proto.CmdStop}) }

func (p *remotePage) Reload() {
	p.mu.Lock()
	crashed, u := p.crashed != nil, p.crashURL
	p.mu.Unlock()
	if crashed {
		p.restart(u)
		return
	}
	p.command(proto.Command{Op: proto.CmdReload})
}

func (p *remotePage) ReloadForSetting(engine.ReloadNoticeReason) { p.Reload() }

// restart replaces an ended tab process with a new one on u.
func (p *remotePage) restart(u string) {
	p.mu.Lock()
	old, closed := p.tab, p.closed
	p.mu.Unlock()
	if closed {
		return
	}
	if old != nil {
		go old.Close()
	}
	if err := p.start(); err != nil {
		return
	}
	if u != "" {
		p.current().Navigate(u)
	}
}

func (p *remotePage) SendInput(ev platform.Event) {
	t := p.current()
	if t == nil || p.isCrashed() {
		return
	}
	if r, ok := ev.(platform.ResizeEvent); ok {
		p.mu.Lock()
		p.w, p.h = r.W, r.H
		p.mu.Unlock()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			t.Resize(ctx, r.W, r.H)
		}()
		return
	}
	t.SendInput(ev)
}

func (p *remotePage) SetVisible(visible bool) {
	p.mu.Lock()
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

// Callbacks the UI waits for get an empty answer (from another
// goroutine, as the engine answers from its loop).

func (p *remotePage) ConfirmClose(done func(ok bool)) { go done(true) }
func (p *remotePage) SendZoomWheel(_ platform.WheelEvent, done func(canceled bool)) {
	go done(false)
}
func (p *remotePage) SelectedText(_ int, fn func(string))            { go fn("") }
func (p *remotePage) HoldTouchScroll() func()                        { return func() {} }
func (p *remotePage) PickerUnzap(fn func(bool))                      { go fn(false) }
func (p *remotePage) PickerZap(_, _ int, fn func(bool))              { go fn(false) }
func (p *remotePage) PickerHover(_, _ int, fn func(engine.PickInfo)) { go fn(engine.PickInfo{}) }
func (p *remotePage) PickerParent(_ int, fn func(engine.PickInfo))   { go fn(engine.PickInfo{}) }
func (p *remotePage) PickerPreview(_ string, _ bool, fn func(engine.PickInfo)) {
	go fn(engine.PickInfo{})
}
func (p *remotePage) PickerSelect(_, _ int, fn func(engine.PickInfo)) { go fn(engine.PickInfo{}) }
func (p *remotePage) ContextImage(_ uint64, fn func(*image.RGBA))     { go fn(nil) }
func (p *remotePage) ContextInspect(_ uint64, fn func(ref string))    { go fn("") }
func (p *remotePage) TranslateInfo(fn func(engine.TranslatePageInfo)) {
	go fn(engine.TranslatePageInfo{})
}

var _ Page = (*remotePage)(nil)
