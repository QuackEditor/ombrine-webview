//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/tabproc/wire"
	"context"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/platform/helper"
	"browser/platform/sandbox"
	"browser/profile"
	"browser/profile/widgets"
	"browser/tabproc/proto"
	_ "browser/tabproc/tab" // the tab process's main
)

func TestMain(m *testing.M) {
	sandbox.RunIfChild()
	os.Exit(m.Run())
}

func skipUnavailable(t *testing.T) {
	t.Helper()
	if _, why := helper.Available(testRequire == sandbox.Reduced); why != "" {
		t.Skip(why)
	}
}

type watcher struct {
	mu    sync.Mutex
	state proto.State
	img   *image.RGBA
	wake  chan struct{}
}

func newWatcher() *watcher { return &watcher{wake: make(chan struct{}, 1)} }

func (w *watcher) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *watcher) onState(s proto.State) { w.mu.Lock(); w.state = s; w.mu.Unlock(); w.poke() }

func (w *watcher) onFrame(img *image.RGBA, _ image.Rectangle) {
	w.mu.Lock()
	if w.img == nil || w.img.Rect != img.Rect {
		w.img = image.NewRGBA(img.Rect)
	}
	copy(w.img.Pix, img.Pix)
	w.mu.Unlock()
	w.poke()
}

// until waits for cond, checked after each state or frame.
func (w *watcher) until(t *testing.T, what string, cond func(proto.State, *image.RGBA) bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		w.mu.Lock()
		ok := cond(w.state, w.img)
		w.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-w.wake:
		case <-deadline:
			w.mu.Lock()
			t.Fatalf("timed out waiting for %s (state %+v)", what, w.state)
		}
	}
}

func green(c color.RGBA) bool { return c.G > 200 && c.R < 40 && c.B < 40 }

// A page from a local server is loaded and painted in the sandboxed tab:
// the document comes through the parent's broker, the pixels through the
// shared memory, the title through the protocol.
func TestTabLoadsAndPaints(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>Hello tab</title><body style="margin:0;background:#00ff00"><p>hi</p>`))
	}))
	defer srv.Close()
	w := newWatcher()
	t0 := time.Now()
	tab, err := Start(Options{W: 320, H: 200, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	t.Logf("started in %v", time.Since(t0))
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the title", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Hello tab" })
	t.Logf("title after %v", time.Since(t0))
	w.until(t, "a green frame", func(_ proto.State, img *image.RGBA) bool {
		return img != nil && green(img.RGBAAt(300, 180))
	})
	t.Logf("green frame after %v", time.Since(t0))
	if err := tab.Err(); err != nil {
		t.Fatal(err)
	}
}

// The tab cannot fetch a URL the parent did not navigate it to: a
// top-level document needs the parent's token.
func TestTabNavigatesOnlyWithToken(t *testing.T) {
	skipUnavailable(t)
	var hitMu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitMu.Lock()
		hits = append(hits, r.URL.Path)
		hitMu.Unlock()
		w.Write([]byte(`<title>ok</title>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	// A navigation message whose token is for another URL.
	tok := tab.net.IssueNavToken(mustParse(t, srv.URL+"/allowed"))
	if err := tab.mux.Notify(proto.KNavigate, proto.Navigate{URL: srv.URL + "/other", Token: tok}.Encode()); err != nil {
		t.Fatal(err)
	}
	if err := tab.Navigate(srv.URL + "/allowed"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the allowed page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ok" })
	hitMu.Lock()
	defer hitMu.Unlock()
	for _, p := range hits {
		if p == "/other" {
			t.Fatal("the tab fetched a document with another URL's token")
		}
	}
}

// Killing the tab in the middle of a load ends it cleanly: the parent's
// fetch for it is cancelled and nothing hangs.
func TestTabKilledMidLoad(t *testing.T) {
	skipUnavailable(t)
	started, gone := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>slow</title>`))
		w.(http.Flusher).Flush()
		once.Do(func() { close(started) })
		<-r.Context().Done()
		close(gone)
	}))
	defer srv.Close()
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader()})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("the load did not start")
	}
	tab.Kill()
	select {
	case <-tab.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("tab not reaped")
	}
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the parent kept fetching for a dead tab")
	}
	if tab.Err() == nil {
		t.Fatal("no error for a killed tab")
	}
}

func mustParse(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A navigation the page starts (here a script) loads through the broker
// with the page's authority: the server sees the first page as referrer.
func TestTabPageNavigation(t *testing.T) {
	skipUnavailable(t)
	referer := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<title>first</title><script>location.href = "/second"</script>`))
		case "/second":
			select {
			case referer <- r.Header.Get("Referer"):
			default:
			}
			w.Write([]byte(`<title>second</title>`))
		}
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page's navigation", func(s proto.State, _ *image.RGBA) bool { return s.Title == "second" })
	if got := <-referer; got != srv.URL+"/" {
		t.Fatalf("referrer %q: the navigation did not carry the page's authority", got)
	}
}

// Close waits for a callback in progress and none runs after it.
func TestCloseWaitsForCallbacks(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>x</title>`))
	}))
	defer srv.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	inCallback, after := false, false
	var once sync.Once
	closed := make(chan struct{})
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnState: func(proto.State) {
		mu.Lock()
		inCallback = true
		select {
		case <-closed:
			after = true
		default:
		}
		mu.Unlock()
		once.Do(func() { close(entered); <-release })
		mu.Lock()
		inCallback = false
		mu.Unlock()
	}})
	if err != nil {
		t.Fatal(err)
	}
	tab.Navigate(srv.URL + "/")
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("no state")
	}
	returned := make(chan struct{})
	go func() { tab.Close(); close(returned) }()
	select {
	case <-returned:
		t.Fatal("Close returned while OnState was running")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-returned
	close(closed)
	mu.Lock()
	defer mu.Unlock()
	if inCallback || after {
		t.Fatal("a callback ran after Close")
	}
}

// Cross-origin reads from a tab are decided by the browser: fetch()
// with CORS (the browser preflights), and embedding without it.
func TestTabCrossOriginFetch(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var seen []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		allow := r.Header.Get("Origin")
		switch r.URL.Path {
		case "/open":
			w.Header().Set("Access-Control-Allow-Origin", allow)
			w.Write([]byte("open"))
		case "/closed":
			w.Write([]byte("closed"))
		case "/rpc":
			w.Header().Set("Access-Control-Allow-Origin", allow)
			w.Header().Set("Access-Control-Allow-Methods", "PUT")
			w.Header().Set("Access-Control-Allow-Headers", "x-custom")
			w.Write([]byte("rpc"))
		case "/inbox":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"mail": "secret"}`))
		}
	}))
	defer other.Close()
	page := `<title>start</title><script>
const o = ` + "`" + other.URL + "`" + `;
const r = [];
const tryFetch = (p, init) => fetch(o + p, init).then(x => x.text(), () => "error");
(async () => {
  r.push(await tryFetch("/open"));
  r.push(await tryFetch("/closed"));
  r.push(await tryFetch("/rpc", {method: "PUT", headers: {"X-Custom": "1"}}));
  r.push(await fetch(o + "/inbox", {mode: "no-cors", credentials: "include"}).then(x => "opaque:" + x.type, () => "error"));
  document.title = r.join(",");
})();
</script>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(page))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	var title string
	w.until(t, "the fetches", func(s proto.State, _ *image.RGBA) bool { title = s.Title; return strings.Contains(s.Title, ",") })
	// no-cors fetch() of a JSON: the browser blocks it, the page sees a
	// network error (in-process the page would get an opaque response;
	// neither can read it).
	if title != "open,error,rpc,error" && title != "open,error,rpc,opaque:opaque" {
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("results %q (server saw %q)", title, seen)
	}
	mu.Lock()
	defer mu.Unlock()
	got := strings.Join(seen, " ")
	if strings.Count(got, "OPTIONS /rpc") != 1 || !strings.Contains(got, "OPTIONS /rpc PUT /rpc") {
		t.Fatalf("expected one preflight then the PUT: %q", got)
	}
}

// When a frame navigates, the browser revokes the frame's previous
// document: the table keeps the top document and the new frame only.
func TestTabFrameNavigationRevokes(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<title>top</title><iframe id=f src="/f1"></iframe>
<script>document.getElementById("f").onload = () => {
  const f = document.getElementById("f");
  if (f.src.endsWith("/f1")) { f.src = "/f2"; } else { document.title = "done"; }
};</script>`))
		default:
			w.Write([]byte(`<p>frame</p>`))
		}
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the second frame", func(s proto.State, _ *image.RGBA) bool { return s.Title == "done" })
	if n := tab.net.Docs.Len(); n != 2 {
		t.Fatalf("%d documents recorded, want 2 (top and the current frame)", n)
	}
}

// How a tab ended reaches the browser: a crash, a kill, a protocol
// violation, or Close (which reports nothing).
func TestTabExit(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>page</title>`))
	}))
	defer srv.Close()
	start := func() (*Tab, *watcher, chan Exit) {
		exits := make(chan Exit, 2)
		w := newWatcher()
		tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
			OnExit: func(e Exit) { exits <- e }})
		if err != nil {
			t.Fatal(err)
		}
		tab.Navigate(srv.URL + "/")
		w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "page" })
		return tab, w, exits
	}
	wait := func(exits chan Exit) Exit {
		select {
		case e := <-exits:
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("no exit reported")
		}
		return Exit{}
	}

	tab, _, exits := start()
	// As the system's out-of-memory killer would (a Go crash exits with
	// status 2 instead).
	killExternally(t, tab.Pid())
	e := wait(exits)
	if e.Reason != ExitCrashed || !externalKillExit(e) || e.URL != srv.URL+"/" {
		t.Fatalf("crash: %+v", e)
	}
	if got := tab.Exit(); got.Reason != ExitCrashed {
		t.Fatalf("Exit after a crash: %+v", got)
	}
	tab.Close()

	tab, _, exits = start()
	tab.Kill()
	if e := wait(exits); e.Reason != ExitKilled {
		t.Fatalf("kill: %+v", e)
	}
	tab.Close()

	tab, _, exits = start()
	tab.handle(wire.Msg{Kind: 200}, nil)
	if e := wait(exits); e.Reason != ExitViolation {
		t.Fatalf("violation: %+v", e)
	}
	tab.Close()

	tab, _, exits = start()
	tab.Close()
	select {
	case e := <-exits:
		t.Fatalf("Close reported an exit: %+v", e)
	default:
	}
	if got := tab.Exit(); got.Reason != ExitClosed {
		t.Fatalf("Exit after Close: %+v", got)
	}
}

// Discarding a frame's context withdraws its broker authority, including
// nested frames, while inherited blank documents leave their parent live.
func TestTabFrameGoneRevokes(t *testing.T) {
	skipUnavailable(t)
	for _, action := range []string{"f.remove()", "f.src = 'about:blank'", "f.srcdoc = '<p>local</p>'"} {
		t.Run(action, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				switch r.URL.Path {
				case "/":
					fmt.Fprintf(w, `<title>top</title><iframe id=f src="/frame"></iframe><script>
var f = document.getElementById('f');
f.onload = () => { f.onload = null; document.title = 'ready'; };
addEventListener('keydown', () => { %s; document.title = 'done'; });
</script>`, action)
				case "/frame":
					w.Write([]byte(`<iframe src="/nested"></iframe>`))
				default:
					w.Write([]byte(`<p>nested</p>`))
				}
			}))
			defer srv.Close()
			watch := newWatcher()
			tab, err := Start(Options{W: 200, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
			if err != nil {
				t.Fatal(err)
			}
			defer tab.Close()
			tab.Navigate(srv.URL + "/")
			watch.until(t, "loaded frames", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
			if n := tab.net.Docs.Len(); n != 3 {
				t.Fatalf("before discard: %d documents, want 3", n)
			}
			tab.SendInput(platform.KeyEvent{Key: "x", Code: "KeyX", Down: true})
			watch.until(t, "discarded frame", func(s proto.State, _ *image.RGBA) bool { return s.Title == "done" })
			deadline := time.Now().Add(5 * time.Second)
			for tab.net.Docs.Len() != 1 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if n := tab.net.Docs.Len(); n != 1 {
				t.Fatalf("after discard: %d documents, want only top", n)
			}
		})
	}
}

// Resizes from many goroutines (a window being dragged) keep the tab
// alive: layouts reach it in the order the browser numbers them.
func TestConcurrentResize(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<body style='background:teal'>resize"))
	}))
	defer srv.Close()
	tab, err := Start(Options{W: 200, H: 150, Loader: netload.NewLoader()})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			tab.Resize(ctx, 200+i*7, 150+i*5)
		}()
	}
	wg.Wait()
	time.Sleep(500 * time.Millisecond)
	if e := tab.Exit(); e.Reason != ExitRunning {
		t.Fatalf("tab ended: %+v (%v)", e, tab.Err())
	}
}

// Back to a site sends its SameSite=Strict cookies, as a history step
// of the browser (not a navigation from the page being left).
func TestBackSendsSameSiteStrict(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var cookies []string
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cookies = append(cookies, r.URL.Path+" "+r.Header.Get("Cookie"))
		mu.Unlock()
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "secret", Path: "/", SameSite: http.SameSiteStrictMode})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>A</title>`))
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>B</title>`))
	}))
	defer b.Close()
	aURL := a.URL
	bURL := strings.Replace(b.URL, "127.0.0.1", "localhost", 1)
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(aURL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "A", func(s proto.State, _ *image.RGBA) bool { return s.Title == "A" })
	if err := tab.Navigate(bURL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "B", func(s proto.State, _ *image.RGBA) bool { return s.Title == "B" })
	if err := tab.Command(proto.Command{Op: proto.CmdBack}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "back to A", func(s proto.State, _ *image.RGBA) bool { return s.Title == "A" && tab.URL() == aURL+"/" })
	mu.Lock()
	defer mu.Unlock()
	var back string
	for _, c := range cookies {
		if strings.HasPrefix(c, "/ ") {
			back = c
		}
	}
	if !strings.Contains(back, "sid=secret") {
		t.Fatalf("back to A did not send SameSite=Strict cookie; requests: %q", cookies)
	}
}

// A data: page loads its images through its own opaque record, and its
// navigations go without the previous site's cookies; view-source: of
// a site loads in the tab. From Grok's and Sol's reviews.
func TestLocalPagesAndViewSource(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" cookie="+r.Header.Get("Cookie"))
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s", Path: "/", SameSite: http.SameSiteStrictMode})
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<title>site</title>"))
		case "/img":
			w.Header().Set("Content-Type", "image/gif")
			w.Write([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"))
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<title>next</title>"))
		}
	}))
	defer srv.Close()
	w := newWatcher()
	l := netload.NewLoader()
	l.AllowPrivateNetwork = true // an opaque page may not reach the loopback test server otherwise
	tab, err := Start(Options{W: 200, H: 100, Scripting: true, Loader: l, OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "site", func(s proto.State, _ *image.RGBA) bool { return s.Title == "site" })
	tab.Navigate("data:text/html,<title>dat</title><img src='" + srv.URL + "/img'><script>setTimeout(()=>location.href='" + srv.URL + "/next',300)</script>")
	w.until(t, "next", func(s proto.State, _ *image.RGBA) bool { return s.Title == "next" })
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	if !slices.Contains(got, "/img cookie=") && !slices.Contains(got, "/img cookie=sid=s") {
		t.Fatalf("the data: page's image was not fetched: %q", got)
	}
	if slices.Contains(got, "/next cookie=sid=s") {
		t.Fatalf("a data: page navigated with the previous site's Strict cookie: %q", got)
	}
	if err := tab.Navigate("view-source:" + srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for tab.URL() != srv.URL+"/" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if tab.URL() != srv.URL+"/" {
		t.Fatalf("view-source did not load: at %q", tab.URL())
	}
}

// The tab's Date and Intl use the browser's time zone, not the
// sandbox's UTC.
func TestTabTimeZone(t *testing.T) {
	skipUnavailable(t)
	t.Setenv("TZ", "Asia/Tokyo")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<script>document.title = "tz " + new Date(0).getTimezoneOffset() + " " + Intl.DateTimeFormat().resolvedOptions().timeZone</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the zone", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "tz ") })
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state.Title != "tz -540 Asia/Tokyo" {
		t.Fatalf("%q", w.state.Title)
	}
}

func TestWidgetTab(t *testing.T) {
	skipUnavailable(t)
	prof := profile.OpenInMemory()
	defer prof.Close()
	store, _ := prof.Widgets()
	app, err := store.Create("Test", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Apply(app.ID, widgets.Change{Write: map[string][]byte{
		"index.html": []byte(`<!doctype html><title>starting</title><script src="run.js"></script>`),
		"run.js": []byte(`var old = localStorage.getItem('saved');localStorage.setItem('saved','x'.repeat(150000));var req=indexedDB.open('deck',1);
req.onupgradeneeded=function(){req.result.createObjectStore('cards')};
req.onerror=function(){document.title='open failed'};
req.onsuccess=function(){
 var tx=req.result.transaction('cards','readwrite');
 var cards=tx.objectStore('cards');
 var read=cards.get('question');
 cards.put('saved card','question');
 tx.onabort=function(){document.title='write failed'};
 tx.oncomplete=function(){document.title=old ? String(old.length)+':'+read.result : 'started'};
};`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	loader := prof.NewLoader()
	for _, want := range []string{"started", "150000:saved card"} {
		w := newWatcher()
		tab, err := Start(Options{Widget: app.ID, WidgetProfile: prof, W: 320, H: 200, Loader: loader, Scripting: true, OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
		if err != nil {
			t.Fatal(err)
		}
		defer tab.Close()
		if err := tab.Navigate(app.ID.Origin() + "/"); err != nil {
			t.Fatal(err)
		}
		w.until(t, want, func(s proto.State, _ *image.RGBA) bool { return s.Title == want })
		if tab.Navigate("https://example.org/") == nil {
			t.Fatal("web navigation in app process")
		}
		if want == "150000:saved card" {
			if err := prof.DeleteWidget(app.ID); err != nil {
				t.Fatal(err)
			}
			select {
			case <-tab.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("deleted app kept running")
			}
		}
		tab.Close()
	}
}
