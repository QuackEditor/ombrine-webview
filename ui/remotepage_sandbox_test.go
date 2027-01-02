//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"browser/engine"
	"browser/internal/i18n"
	"browser/netload"
	"browser/platform"
	"browser/platform/headless"
	"browser/platform/helper"
	"browser/platform/sandbox"
	_ "browser/tabproc/tab" // the tab process role of this test binary
)

func TestMain(m *testing.M) {
	sandbox.RunIfChild()
	os.Exit(m.Run())
}

// With BROWSER_TAB_PROCESS=1 a tab's page runs in a sandboxed tab
// process: it loads, navigates by link, goes back, finds text, and a
// crash leaves a page that reloads.
func TestRemoteTab(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/one":
			w.Write([]byte(`<title>One</title><body style="margin:0"><a href="/three" target=_blank style="display:block;height:100px">new tab</a><a id=l href="/two">next</a><p>needle haystack needle</p>`))
		case "/three":
			w.Write([]byte(`<title>Three</title>`))
		default:
			w.Write([]byte(`<title>Two</title><p>second</p>`))
		}
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL+"/one")
	var rp *remotePage
	var first *tab
	h.waitFor("the remote page", func(b *Browser) bool {
		p, ok := b.cur().page.(*remotePage)
		rp, first = p, b.cur()
		return ok && b.cur().title == "One"
	})
	h.waitFor("the committed URL in the address bar", func(b *Browser) bool { return b.cur().url == srv.URL+"/one" })

	// Navigate (as the address bar does), then back.
	h.onUI(func(b *Browser) { b.cur().page.Navigate(srv.URL + "/two") })
	h.waitFor("the second page", func(b *Browser) bool { return b.cur().title == "Two" })
	h.onUI(func(b *Browser) { b.cur().page.Back() })
	h.waitFor("back to the first page", func(b *Browser) bool { return b.cur().title == "One" })
	// The address bar follows (the browser committed the page again).
	h.waitFor("the first URL again", func(b *Browser) bool { return b.cur().url == srv.URL+"/one" })

	// A target=_blank link the user clicks opens a new tab, also in a
	// tab process, which loads the link.
	h.onUI(func(b *Browser) {
		p := b.cur().page
		p.SendInput(platform.MouseEvent{X: 20, Y: 50, Kind: platform.MouseMove})
		p.SendInput(platform.MouseEvent{X: 20, Y: 50, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
		p.SendInput(platform.MouseEvent{X: 20, Y: 50, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	})
	h.waitFor("the new tab's page", func(b *Browser) bool {
		for _, x := range b.tabs {
			if _, ok := x.page.(*remotePage); ok && x.title == "Three" {
				return true
			}
		}
		return false
	})
	h.onUI(func(b *Browser) {
		for i, x := range b.tabs {
			if x == first {
				b.switchTab(i)
			}
		}
	})

	// A refused connection: the tab's error page shows the failed URL,
	// as in one process, since the browser saw that navigation fail
	// (broker/failure.go). A navigation the browser saw no failure of (a
	// compromised tab could ignore it) never shows the tab's word: the
	// address goes back to the committed URL (showAddressLocked).
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL + "/x"
	dead.Close()
	var shown string
	h.onUI(func(b *Browser) {
		shown = string(b.addr)
		b.setAddrOptimistic(first, deadURL)
		if string(b.addr) == shown {
			t.Error("the optimistic address did not show")
		}
		first.page.Navigate(deadURL)
	})
	h.waitFor("the failed URL on the error page", func(b *Browser) bool { return string(b.addr) == deadURL })

	// The page's frames reach the UI.
	var painted bool
	h.waitFor("a frame", func(b *Browser) bool {
		first.page.ReadFrame(func(img *image.RGBA, _ image.Rectangle) { painted = img != nil && img.Rect.Dx() > 0 })
		return painted
	})

	// A crash: a dimmed page with the crash message, then Reload
	// starts a new tab process on the committed page.
	pid := rp.current().Pid()
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
	h.waitFor("the crash message", func(b *Browser) bool { return strings.Contains(first.title, "stopped working") })
	h.onUI(func(b *Browser) { first.page.Reload() })
	h.waitFor("the page after a reload", func(b *Browser) bool { return first.title == "One" })
	if rp.current().Pid() == pid {
		t.Fatal("reload did not start a new tab process")
	}
}

// A page made for a muted tab is muted before its tab process starts,
// and so is the process a reload starts after a crash.
func TestRemotePageStartsMuted(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	p, err := newRemotePage(engine.Config{Width: 64, Height: 64, Loader: netload.NewLoader()}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	old := p.current()
	if old == nil || !old.AudioMuted() {
		t.Fatal("the tab process started unmuted")
	}
	old.Kill()
	deadline := time.Now().Add(10 * time.Second)
	for !p.isCrashed() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	p.Reload()
	if cur := p.current(); cur == nil || cur == old || !cur.AudioMuted() {
		t.Fatal("the restarted tab process is not muted")
	}
}

// Closing a page while Reload starts a new tab process for it (after a
// crash) leaves no process running.
func TestRemoteCloseDuringRestart(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	for _, delay := range []time.Duration{0, 5 * time.Millisecond, 20 * time.Millisecond} {
		p, err := newRemotePage(engine.Config{Width: 64, Height: 64, Loader: netload.NewLoader()}, false, false)
		if err != nil {
			t.Fatal(err)
		}
		old := p.current()
		old.Kill()
		deadline := time.Now().Add(10 * time.Second)
		for !p.isCrashed() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		done := make(chan struct{})
		go func() { p.Reload(); close(done) }()
		time.Sleep(delay)
		p.Close()
		<-done
		if t2 := p.current(); t2 != nil && t2 != old {
			select {
			case <-t2.Done():
			case <-time.After(5 * time.Second):
				t2.Close()
				t.Fatalf("delay %v: a tab process outlived its closed page", delay)
			}
		}
	}
}

// A page in a tab process gets the browser's context menu on a right
// click, and its "Open link in new tab" opens the link; a long press
// selects a word with the selection handles, which go away when the
// tab process crashes.
func TestRemoteMenuAndSelection(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/next":
			w.Write([]byte(`<title>Next</title>`))
		default:
			w.Write([]byte(`<title>Menu</title><body style="margin:0;font:20px sans-serif"><a href="/next" style="display:block;height:60px">a link</a><p style="margin:0">Wonderful words</p>`))
		}
	}))
	defer srv.Close()
	h := newTouchKbdHarness(t, srv.URL+"/")
	var first *tab
	h.waitFor("the remote page", func(b *Browser) bool {
		_, ok := b.cur().page.(*remotePage)
		first = b.cur()
		return ok && b.cur().title == "Menu"
	})
	h.onUI(func(b *Browser) {
		p := b.cur().page
		p.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseMove})
		p.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseDown, Button: platform.ButtonRight, Buttons: platform.ButtonsRight})
		p.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseUp, Button: platform.ButtonRight})
	})
	open := i18n.T("spellcheck.open_link_new_tab", "Open link in new tab")
	h.waitFor("the link's menu", func(b *Browser) bool {
		if b.fx.menu == nil {
			return false
		}
		for _, e := range b.fx.menu.entries {
			if e.label == open && e.act != nil {
				e.act()
				return true
			}
		}
		return false
	})
	h.waitFor("the link opened from the menu", func(b *Browser) bool {
		for _, x := range b.tabs {
			if x != first && x.title == "Next" {
				return true
			}
		}
		return false
	})
	h.onUI(func(b *Browser) {
		for i, x := range b.tabs {
			if x == first {
				b.switchTab(i)
			}
		}
	})
	var press <-chan engine.TouchPress
	h.onUI(func(b *Browser) { press = first.page.TouchLongPress(20, 70, 0) })
	if r := <-press; r != engine.TouchPressSelection {
		t.Fatalf("long press: %d", r)
	}
	h.waitFor("the selection handles", func(b *Browser) bool {
		return b.tch.ov.t == first && b.tch.ov.sel.Active && b.tch.ov.sel.Text == "Wonderful"
	})
	rp := first.page.(*remotePage)
	if p, err := os.FindProcess(rp.current().Pid()); err == nil {
		p.Kill()
	}
	h.waitFor("the handles gone with the crash", func(b *Browser) bool { return b.tch.ov.t == nil && !b.tch.ov.sel.Active })
}

// touchHeadless is a headless window with a touch screen (the UI wires
// the touch selection only there).
type touchHeadless struct{ *headless.Window }

func (touchHeadless) SetTouchEvents(bool) {}

// newTouchKbdHarness is newKbdHarness on a touch screen window.
func newTouchKbdHarness(t *testing.T, home string) *kbdHarness {
	t.Helper()
	h := &kbdHarness{t: t, win: headless.New(900, 600), done: make(chan error, 1)}
	got := make(chan *Browser, 1)
	go func() {
		h.done <- run(Config{Window: touchHeadless{h.win}, Home: home, Width: 900, Height: 530, Quiet: true}, func(b *Browser) { got <- b })
	}()
	select {
	case h.b = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("browser did not start")
	}
	t.Cleanup(h.close)
	return h
}

// A tab-process tab's back/forward list reaches the session (saved,
// restored, the back menu), not only its current URL.
func TestRemoteTabSessionHistory(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>" + r.URL.Path + "</title>"))
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL+"/a")
	h.waitFor("the remote page", func(b *Browser) bool {
		_, ok := b.cur().page.(*remotePage)
		return ok && b.cur().title == "/a"
	})
	h.onUI(func(b *Browser) { b.cur().page.Navigate(srv.URL + "/b") })
	h.waitFor("the session history", func(b *Browser) bool {
		x := &b.cur().x
		return len(x.sess) == 2 && x.sessIdx == 1 && x.sess[0].URL == srv.URL+"/a" && x.sess[1].URL == srv.URL+"/b"
	})
	h.onUI(func(b *Browser) {
		if es, cur := b.cur().page.SessionHistoryNow(); len(es) != 2 || cur != 1 {
			t.Errorf("back menu history %v %d", es, cur)
		}
	})
}

func TestRemoteDiscardRestoresHistory(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>` + r.URL.Path + `</title><p>safe to discard</p><script>
if(location.pathname==='/first') {
 if(sessionStorage.getItem('discard-test')==='saved') document.title='/restored-session';
 else sessionStorage.setItem('discard-test','saved');
}</script>`))
	}))
	defer srv.Close()
	win := headless.New(900, 600)
	browser, done := startMenuUI(t, Config{Window: win, Home: srv.URL + "/prior", Width: 900, Height: 530, Quiet: true, Scripting: true})
	h := &kbdHarness{t: t, b: browser, win: win, done: done}
	t.Cleanup(h.close)
	var first *tab
	var rp *remotePage
	h.waitFor("first remote load", func(b *Browser) bool {
		first = b.cur()
		rp, _ = first.page.(*remotePage)
		return rp != nil && !first.loading && first.title == "/prior"
	})
	h.onUI(func(b *Browser) { first.page.Navigate(srv.URL + "/first") })
	h.waitFor("second history entry", func(b *Browser) bool { return first.title == "/first" && !first.loading && len(first.x.sess) >= 2 })
	old := rp.current()
	h.onUI(func(b *Browser) { b.newTab(srv.URL + "/second") })
	h.waitFor("background", func(b *Browser) bool { return b.cur() != first && !b.cur().loading })
	h.onUI(func(b *Browser) {
		if !b.discardTab(first) {
			t.Error("discard did not start")
		}
	})
	h.waitFor("discarded", func(b *Browser) bool { return first.x.disc != nil && !first.x.checking })
	select {
	case <-old.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("discard left process alive")
	}
	h.onUI(func(b *Browser) { b.switchTab(b.tabIndex(first)) })
	h.waitFor("restored", func(b *Browser) bool {
		next, ok := first.page.(*remotePage)
		return ok && next != rp && !first.loading && first.title == "/restored-session"
	})
	h.onUI(func(b *Browser) { first.page.Back() })
	h.waitFor("restored back history", func(b *Browser) bool { return first.title == "/prior" && !first.loading })
}

func TestInspectSandboxDock(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	h, target, dock := startInspectDock(t)
	if _, ok := target.page.(*remotePage); !ok {
		t.Fatal("expected sandboxed tab")
	}
	waitBody := func(text string) {
		t.Helper()
		waitUntil(t, text, func() bool {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			found := false
			return dock.page.Do(ctx, func(d *engine.Doc) {
				if body := d.Document().Body(); body != nil {
					found = strings.Contains(body.TextContent(), text)
				}
			}) && found
		})
	}
	waitBody("p#chosen")
	h.call(func() {
		for _, kind := range []platform.MouseKind{platform.MouseMove, platform.MouseDown, platform.MouseUp} {
			ev := platform.MouseEvent{X: 18, Y: 24, Kind: kind, Button: platform.ButtonRight}
			if kind == platform.MouseDown {
				ev.Buttons = platform.ButtonsRight
			}
			target.page.SendInput(ev)
		}
	})
	waitUntil(t, "Inspect menu", func() bool {
		clicked := false
		h.call(func() {
			if m := h.b.fx.menu; m != nil && len(m.entries) > 0 {
				i := len(m.entries) - 1
				if m.entries[i].label == i18n.T("inspect.inspect", "Inspect") {
					h.b.activateEntry(m, i)
					clicked = true
				}
			}
		})
		return clicked
	})
	waitBody("Computed style")
	waitBody("p#chosen")
}
