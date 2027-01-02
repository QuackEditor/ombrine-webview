package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

func TestRemoteLocalClaimsStayOpaque(t *testing.T) {
	var shown string
	p := &remotePage{cfg: engine.Config{OnURL: func(u string) { shown = u }}}

	for _, claim := range []string{"data:text/html,login", "blob:https://bank.example/id", "about:settings", "about:srcdoc"} {
		p.localURL = ""
		p.showAddress("https://old.example/", claim, true)
		if shown != "data:" && shown != "about:blank" {
			t.Fatalf("local claim %q shown as %q", claim, shown)
		}
		p.showAddress("https://old.example/", "https://bank.example/", true)
		if shown != "data:" && shown != "about:blank" {
			t.Fatalf("later claim restored trust: %q", shown)
		}
	}
}

func TestRemoteEmptyRevertAndPending(t *testing.T) {
	var shown string
	var sec engine.PageSecurity
	p := &remotePage{cfg: engine.Config{OnURL: func(u string) { shown = u }, OnSecurity: func(_ string, s engine.PageSecurity) { sec = s }}}

	p.pendingAddress("", "https://user:pass@bank.example/")
	if shown != "https://bank.example/" || !sec.Pending || sec.Committed.URL != "" {
		t.Fatalf("pending %q %+v", shown, sec)
	}
	p.showAddress("", "", true)
	if shown != "" || sec.Pending {
		t.Fatalf("revert %q %+v", shown, sec)
	}

	p.shownURL = "https://old.example/"
	p.pendingAddress("https://old.example/", "http://new.example/")
	if !sec.Pending || sec.Committed.URL != "https://old.example/" || shown != "http://new.example/" {
		t.Fatalf("existing document pending %q %+v", shown, sec)
	}
}

func TestRemoteDialogBudget(t *testing.T) {
	calls := 0
	p := &remotePage{cfg: engine.Config{OnJSDialog: func(r engine.DialogRequest) engine.DialogResult {
		calls++
		if calls > 1 && calls <= remoteAuthPerMinute && !r.OfferSuppress {
			t.Error("suppression checkbox hidden")
		}
		return engine.DialogResult{}
	}}}
	defer p.Close()
	for range 20 {
		p.onDialog(proto.Dialog{Kind: "alert"}, nil)
	}
	if calls != remoteAuthPerMinute {
		t.Fatalf("%d dialogs", calls)
	}
	p.dialogRecent = []time.Time{time.Now().Add(-2 * time.Minute)}
	p.onDialog(proto.Dialog{Kind: "alert"}, nil)
	if calls != remoteAuthPerMinute+1 {
		t.Fatal("budget did not recover")
	}
}

func TestRemoteInternalBrowserNavigation(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>web</title>"))
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL)
	h.waitFor("remote page", func(b *Browser) bool { return b.cur().title == "web" })
	for _, how := range []string{"typed", "settings", "internal", "direct", "restore"} {
		h.onUI(func(b *Browser) {
			tb := b.newTab(srv.URL)
			if _, ok := tb.page.(*remotePage); !ok {
				t.Fatalf("expected remote page, got %T", tb.page)
			}
			switch how {
			case "direct":
				tb.page.Navigate("about:newtab")
			case "restore":
				tb.page.NavigateRestore("about:settings", 0, 0)
			case "typed":
				b.navigateInput(tb, "about:settings")
			case "settings":
				b.openSettings("about:settings")
			case "internal":
				b.openInternal("about:downloads")
			}
			if _, ok := b.cur().page.(*engine.Page); !ok {
				t.Errorf("%s left page %T", how, b.cur().page)
			}
		})
	}
}

func TestCanceledRemoteDialogRemoved(t *testing.T) {
	h := newKbdHarness(t, "about:blank")
	var handler func(engine.DialogRequest) engine.DialogResult
	h.onUI(func(b *Browser) { handler = b.dialogHandler(b.cur()) })
	closed := make(chan struct{})
	result := make(chan engine.DialogResult, 1)
	go func() { result <- handler(engine.DialogRequest{Kind: "alert", Closed: closed}) }()
	h.waitFor("dialog", func(b *Browser) bool { return b.cur().dialog != nil })
	close(closed)
	select {
	case r := <-result:
		if !r.Abort {
			t.Fatal("canceled dialog not aborted")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dialog waiter stuck")
	}
	h.waitFor("dialog removed", func(b *Browser) bool { return b.cur().dialog == nil })
}

func TestRemoteDownloadProfileAndPrompt(t *testing.T) {
	prof := profile.OpenInMemory()
	defer prof.Close()
	p := &remotePage{cfg: engine.Config{Profile: prof}}
	defer p.Close()
	req, ok := p.downloadRequest(host.Download{Download: proto.Download{URL: "https://example.test/file"}, CrossSiteAncestor: true})
	if !ok || req.Permissions != prof.PermissionPrefs() || !req.CrossSiteAncestor || req.Tab != p {
		t.Fatalf("download context lost: %+v", req)
	}
	h := newKbdHarness(t, "about:blank")
	var tb *tab
	h.onUI(func(b *Browser) {
		tb = b.cur()
		tb.page.Close()
		tb.page = p
	})
	s := &dlShared{wins: []*Browser{h.b}}
	s.askAutoDownload(p, "https://example.test", func(bool, bool) {})
	h.waitFor("remote download prompt", func(b *Browser) bool {
		return len(b.dl.prompts) == 1 && b.dl.prompts[0].tab == tb
	})
}

func TestRemoteLocalDocumentNavigation(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>web</title>"))
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL)
	h.waitFor("web commit", func(b *Browser) bool { return b.cur().title == "web" })
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "data:text/html,<title>local</title>") })
	h.waitFor("opaque local document", func(b *Browser) bool {
		return b.cur().title == "local" && b.cur().url == "data:" && tabSiteKind(b.cur()) != siteSecure
	})
}

func TestRemoteNewTabNavigateError(t *testing.T) {
	skipNoTabProcess(t)
	var mu sync.Mutex
	var shown string
	var sec engine.PageSecurity
	p, err := newRemotePage(engine.Config{Width: 100, Height: 100, Loader: netload.NewLoader(),
		OnURL:      func(u string) { mu.Lock(); shown = u; mu.Unlock() },
		OnSecurity: func(_ string, s engine.PageSecurity) { mu.Lock(); sec = s; mu.Unlock() },
	}, false, false)
	if err != nil {
		if p != nil {
			p.Close()
		}
		t.Fatal(err)
	}
	defer p.Close()
	checkEmpty := func() {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if shown != "" || sec.Pending {
			t.Fatalf("failed navigation retained %q %+v", shown, sec)
		}
	}
	// Invalid HTTP form: no token, no document, no transport send.
	p.Navigate("https:bank.example")
	checkEmpty()
	// The loading transition without a commit must clear a new tab too.
	p.navStarted(p.current())
	p.pendingURL(p.current(), "https://bank.example/")
	p.onState(proto.State{Loading: true})
	p.onState(proto.State{Loading: false})
	checkEmpty()
}

// A tab that went in-process for an internal page goes back to a tab
// process for the web: typed, or a link of the new tab page.
func TestRemoteInternalBackToTabProcess(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>web</title>"))
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL)
	h.waitFor("remote page", func(b *Browser) bool { return b.cur().title == "web" })
	h.onUI(func(b *Browser) { b.openNewTab() })
	h.waitFor("in-process new tab page", func(b *Browser) bool {
		_, ok := b.cur().page.(*engine.Page)
		return ok
	})
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), srv.URL+"/again") })
	h.waitFor("back in a tab process", func(b *Browser) bool {
		_, ok := b.cur().page.(*remotePage)
		return ok && b.cur().title == "web"
	})
}

// A data: URL typed in a tab showing an internal page runs in a tab
// process, not in the browser's. From agy's review.
func TestRemoteInternalDataToTabProcess(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	h := newKbdHarness(t, "about:blank")
	h.onUI(func(b *Browser) { b.openNewTab() })
	h.waitFor("in-process new tab page", func(b *Browser) bool {
		_, ok := b.cur().page.(*engine.Page)
		return ok
	})
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "data:text/html,<title>dat</title>") })
	h.waitFor("data: page in a tab process", func(b *Browser) bool {
		_, ok := b.cur().page.(*remotePage)
		return ok && b.cur().title == "dat"
	})
}

// A search typed in a tab showing an internal page goes to a tab
// process, which builds the results; the browser makes the request and
// the address bar shows the terms.
func TestRemoteInternalSearchToTabProcess(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "gopher" {
			hits.Add(1)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<div class="result"><h2 class="result__title"><a class="result__a" href="https://go.dev/">Go</a></h2></div>`))
	}))
	defer srv.Close()
	old := engine.SearchEndpoint
	engine.SearchEndpoint = srv.URL + "/html/"
	defer func() { engine.SearchEndpoint = old }()
	h := newKbdHarness(t, "about:blank")
	h.onUI(func(b *Browser) { b.openNewTab() })
	h.waitFor("in-process new tab page", func(b *Browser) bool {
		_, ok := b.cur().page.(*engine.Page)
		return ok
	})
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), engine.SearchURL("gopher")) })
	h.waitFor("results in a tab process", func(b *Browser) bool {
		_, ok := b.cur().page.(*remotePage)
		return ok && strings.HasPrefix(b.cur().title, "gopher") && b.cur().url == "about:search?q=gopher"
	})
	if hits.Load() != 1 {
		t.Errorf("%d searches", hits.Load())
	}
}

// skipNoTabProcess skips a test that starts tab processes where this
// build or system has none (the tab role and its TestMain are in
// remotepage_sandbox_test.go, built with tabProcessBuild).
func skipNoTabProcess(t *testing.T) {
	t.Helper()
	if !tabProcessBuild {
		t.Skip("no tab processes in this build")
	}
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
}

func TestShownCommittedBlobURL(t *testing.T) {
	u := "blob:https://example.test/recorded"
	if got := shownTabURL(u, u+"#fragment"); got != u+"#fragment" {
		t.Fatalf("recorded blob hidden: %q", got)
	}
	if got := shownTabURL("https://example.test/", u); got != "about:blank" {
		t.Fatalf("unrecorded blob trusted: %q", got)
	}
}
