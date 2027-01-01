//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/contentblock"
	"browser/engine"
	"browser/netload"
	"browser/platform"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrivacySandbox(t *testing.T) {
	skipUnavailable(t)
	var scriptHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/script":
			scriptHits.Add(1)
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`document.title="external"`))
		case "/ad.png":
			w.Write([]byte("image"))
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>blocked</title><style>body{margin:0;background:#00ff00}.advert{position:fixed;inset:0;background:red}</style><div class="advert">ad</div><div class="consent" style="position:fixed;inset:0;background:red">consent</div><div id="keep" style="width:100px;height:30px;background:blue">keep</div><script>document.title=privacyFlag===true?"before":"late"</script><script src="/script"></script><img src="/ad.png" style="position:fixed;inset:0;width:320px;height:200px;background:red"><iframe src="/ad-frame" style="position:fixed;inset:0;width:320px;height:200px;background:red"></iframe>`))
		}
	}))
	defer srv.Close()
	svc := contentblock.New(contentblock.Options{Rules: "127.0.0.1##.advert\n127.0.0.1##.consent:has-text(consent)\n/ad-frame$subdocument\n127.0.0.1##+js(set-constant, privacyFlag, true)\n/ad.png$image\n/script$script\nother.invalid##.secret"})
	defer svc.Close()
	loader := netload.NewLoader()
	loader.Blocker = svc
	var tier atomic.Uint32
	tier.Store(uint32(profile.JSBlocked))
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 200, Loader: loader, Scripting: true, OnState: w.onState, OnFrame: w.onFrame, SiteJSTier: func(*url.URL) (profile.JSTier, bool) { return profile.JSTier(tier.Load()), true }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.until(t, "blocked script and cosmetic", func(s proto.State, img *image.RGBA) bool {
		return s.Title == "blocked" && !s.Loading && img != nil && green(img.RGBAAt(300, 180))
	})
	d, ok := tab.net.Docs.Top()
	if !ok {
		t.Fatal("no document")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// Even a child claiming a script destination cannot fetch it while blocked.
	_, body, err := tab.net.Do(ctx, broker.NetRequest{Client: d.ID, URL: srv.URL + "/script", Dest: netload.DestScript, Mode: "no-cors", Credentials: "omit"})
	if body != nil {
		body.Close()
	}
	if err == nil || scriptHits.Load() != 0 {
		t.Fatal("blocked site fetched a script", err, scriptHits.Load())
	}
	// Mislabelled fetches may not receive a JavaScript MIME response either.
	_, body, err = tab.net.Do(ctx, broker.NetRequest{Client: d.ID, URL: srv.URL + "/script", Dest: netload.DestEmpty, Mode: "same-origin", Credentials: "omit"})
	if body != nil {
		body.Close()
	}
	if err == nil {
		t.Fatal("mislabelled script response admitted")
	}
	n, on, active, id := tab.ContentBlocking()
	if n < 2 || !on || !active || id == 0 || svc.PageByID(id) == nil {
		t.Fatalf("shield %d %v %v %d", n, on, active, id)
	}
	if !tab.validPickedRule("127.0.0.1##.ad", false) {
		t.Fatal("valid picker rule refused")
	}
	for _, f := range []string{"@@||other.invalid^", "other.invalid##.ad", "127.0.0.1##.ad\n||other.invalid^", "127.0.0.1##+js(set-constant, x, true)"} {
		if tab.validPickedRule(f, false) {
			t.Fatalf("unsafe picker proposal: %q", f)
		}
	}
	rules, err := tab.net.Rules(d.URL.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range rules.Selectors {
		if s == ".secret" {
			t.Fatal("other site rule disclosed")
		}
	}
	if _, err := tab.net.Rules("https://other.invalid/"); err == nil {
		t.Fatal("arbitrary policy query admitted")
	}
	tier.Store(uint32(profile.JSAllowed))
	if err := tab.Command(proto.Command{Op: proto.CmdReloadSetting, Str: string(engine.ReloadReasonJS)}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "scriptlet before page script", func(s proto.State, _ *image.RGBA) bool { return s.Title == "before" && !s.Loading })
	selected := make(chan engine.PickInfo, 1)
	tab.Pick(proto.Pick{Op: "preview", Filter: "127.0.0.1###keep", Hide: true}, func(i engine.PickInfo, _ bool) { selected <- i })
	select {
	case i := <-selected:
		if !i.OK || i.Count != 1 {
			t.Fatalf("picker preview %+v", i)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("picker timeout")
	}
	tab.Pick(proto.Pick{Op: "end"}, nil)
	zapped := make(chan bool, 1)
	tab.Pick(proto.Pick{Op: "zap", X: 5, Y: 5}, func(_ engine.PickInfo, ok bool) { zapped <- ok })
	select {
	case ok := <-zapped:
		if !ok {
			t.Fatal("zap failed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("zap timeout")
	}
	tab.Pick(proto.Pick{Op: "unzap"}, func(_ engine.PickInfo, ok bool) { zapped <- ok })
	select {
	case ok := <-zapped:
		if !ok {
			t.Fatal("unzap failed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("unzap timeout")
	}

	// The request-log capability belongs to this tab, even for the same URL.
	w2 := newWatcher()
	other, err := Start(Options{W: 100, H: 100, Loader: loader, OnState: w2.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err = other.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w2.until(t, "second tab", func(s proto.State, _ *image.RGBA) bool { return s.Title == "blocked" && !s.Loading })
	_, _, _, id2 := other.ContentBlocking()
	if id2 == 0 || id2 == id {
		t.Fatal("tabs share shield identity")
	}
}

func TestPrivacySavedTiersSandbox(t *testing.T) {
	skipUnavailable(t)
	for _, tier := range []profile.JSTier{profile.JSBlocked, profile.JSFirstParty, profile.JSAllowed} {
		t.Run(tier.String(), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/third.js" {
					w.Header().Set("Content-Type", "text/javascript")
					w.Write([]byte(`document.title="third"`))
					return
				}
				w.Header().Set("Content-Type", "text/html")
				host := r.Host
				w.Write([]byte(`<title>blocked</title><script>document.title="first"</script><script src="http://localhost:` + strings.Split(host, ":")[1] + `/third.js"></script>`))
			}))
			defer srv.Close()
			prof := profile.OpenInMemory()
			defer prof.Close()
			if err := prof.Prefs().SetSiteJSTier("127.0.0.1", tier); err != nil {
				t.Fatal(err)
			}
			w := newWatcher()
			tab, err := Start(Options{W: 200, H: 100, Loader: netload.NewLoader(), Profile: prof, Scripting: true, OnState: w.onState})
			if err != nil {
				t.Fatal(err)
			}
			defer tab.Close()
			if err := tab.Navigate(srv.URL); err != nil {
				t.Fatal(err)
			}
			want := map[profile.JSTier]string{profile.JSBlocked: "blocked", profile.JSFirstParty: "first", profile.JSAllowed: "third"}[tier]
			w.until(t, "tier "+want, func(s proto.State, _ *image.RGBA) bool { return s.Title == want && !s.Loading })
			lifecycleWait(t, "reported tier", func() bool {
				st := tab.JavaScriptState()
				return st.Known && profile.JSTier(st.Tier) == tier && (tier == profile.JSAllowed || st.Scripts > 0)
			})
		})
	}
}

func TestPrivacyLargePolicyAndLiveStyles(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>style</title><body style="margin:0;background:red"><div style="height:200px"></div>`))
	}))
	defer srv.Close()
	var rules strings.Builder
	for i := 0; i < 8000; i++ {
		fmt.Fprintf(&rules, "127.0.0.1##.class%d-long-selector\n", i)
	}
	svc := contentblock.New(contentblock.Options{Rules: rules.String()})
	defer svc.Close()
	loader := netload.NewLoader()
	loader.Blocker = svc
	if err := svc.SetUserStyle("127.0.0.1", "body{background:#00ff00!important}"); err != nil {
		t.Fatal(err)
	}
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Loader: loader, OnState: w.onState, OnFrame: w.onFrame})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.until(t, "large policy and user style", func(s proto.State, img *image.RGBA) bool {
		return s.Title == "style" && img != nil && green(img.RGBAAt(100, 50))
	})
	if err = svc.SetUserStyle("127.0.0.1", "body{background:blue!important}"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "live style update", func(_ proto.State, img *image.RGBA) bool {
		return img != nil && img.RGBAAt(100, 50).B > 200 && img.RGBAAt(100, 50).G < 40
	})
}

func TestPrivacyReloadNotice(t *testing.T) {
	skipUnavailable(t)
	var loads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/favicon.ico" { // the tab fetches it now that OnFavicon is wired
			loads.Add(1)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>draft</title><body style="margin:0"><input style="width:180px;height:40px" autofocus>`))
	}))
	defer srv.Close()
	var tier atomic.Uint32
	tier.Store(uint32(profile.JSAllowed))
	notices := make(chan engine.ReloadNotice, 8)
	watch := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Loader: netload.NewLoader(), Scripting: true, OnState: watch.onState, OnFrame: watch.onFrame, SiteJSTier: func(*url.URL) (profile.JSTier, bool) { return profile.JSTier(tier.Load()), true }, OnReloadNotice: func(n engine.ReloadNotice) { notices <- n }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	watch.until(t, "draft", func(s proto.State, img *image.RGBA) bool { return s.Title == "draft" && !s.Loading && img != nil })
	click(tab, 20, 20)
	tab.SendInput(platform.KeyEvent{Key: "a", Text: "a", Down: true})
	tier.Store(uint32(profile.JSBlocked))
	if err = tab.Command(proto.Command{Op: proto.CmdReloadSetting, Str: string(engine.ReloadReasonJS)}); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-notices:
		if n.Reason != engine.ReloadReasonJS || !n.Needed || n.Site != "127.0.0.1" {
			t.Fatalf("notice %+v", n)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("no reload notice")
	}
	if loads.Load() != 1 {
		t.Fatal("setting reload lost draft")
	}
}
