//go:build (linux && !android && !nogpu) || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

func click(tab *Tab, x, y int) {
	tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseMove})
	tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseUp, Button: platform.ButtonLeft})
}

// A page's dialog, new tab and download reach the browser with the
// browser's own records: the dialog names the document's origin, the
// new tab and the download name the document that asked as opener and
// initiator, and the new tab's navigation carries that authority.
func TestTabPageUI(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var referers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		referers = append(referers, r.URL.Path+" "+r.Header.Get("Referer")+" "+r.Header.Get("Sec-Fetch-Site"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0">
<a href="/new" target=_blank style="display:block;height:100px">new</a>
<a href="/file.bin" download style="display:block;height:100px">file</a>
<script>onload = () => { alert("hello"); document.title = "after" }</script>`))
		default:
			w.Write([]byte(`<title>new page</title>`))
		}
	}))
	defer srv.Close()
	w := newWatcher()
	dialogs := make(chan proto.Dialog, 4)
	tabs := make(chan OpenTab, 4)
	downloads := make(chan Download, 4)
	tab, err := Start(Options{W: 320, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnDialog: func(d proto.Dialog, _ <-chan struct{}) proto.DialogResult {
			dialogs <- d
			return proto.DialogResult{OK: true}
		},
		OnOpenTab:  func(r OpenTab) { tabs <- r },
		OnDownload: func(r Download) { downloads <- r },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-dialogs:
		if d.Kind != "alert" || d.Message != "hello" || d.Origin != srv.URL {
			t.Fatalf("dialog %+v", d)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no dialog")
	}
	w.until(t, "the page after its dialog", func(s proto.State, img *image.RGBA) bool { return s.Title == "after" && img != nil })

	click(tab, 20, 50)
	var nt OpenTab
	select {
	case nt = <-tabs:
		if nt.URL != srv.URL+"/new" || nt.From.URL() != srv.URL+"/" {
			t.Fatalf("new tab %+v", nt)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no new tab")
	}
	click(tab, 20, 150)
	select {
	case d := <-downloads:
		if d.URL != srv.URL+"/file.bin" || d.Initiator == nil || d.Initiator.String() != srv.URL+"/" || d.Origin != srv.URL || d.Activation.IsZero() {
			t.Fatalf("download %+v", d)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no download")
	}

	// The new tab's first navigation goes as the opener's link.
	w2 := newWatcher()
	tab2, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w2.onFrame, OnState: w2.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab2.Close()
	if err := tab2.NavigateFrom(nt.URL, nt.From, nt.ReferrerPolicy); err != nil {
		t.Fatal(err)
	}
	w2.until(t, "the new tab's page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "new page" })
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, r := range referers {
		if strings.HasPrefix(r, "/new ") {
			found = true
			if r != "/new "+srv.URL+"/ same-origin" {
				t.Errorf("new tab request %q", r)
			}
		}
	}
	if !found {
		t.Error("the new tab's page was not requested")
	}
}

// A page opens a tab only right after the user's input, once per input.
func TestActivationConsumed(t *testing.T) {
	var tab Tab
	if tab.consumeActivation() {
		t.Fatal("activation without input")
	}
	tab.noteInput(platform.MouseEvent{Kind: platform.MouseMove})
	if tab.consumeActivation() {
		t.Fatal("a mouse move activated")
	}
	tab.noteInput(platform.KeyEvent{Key: "a", Down: true})
	if !tab.consumeActivation() || tab.consumeActivation() {
		t.Fatal("a key press should allow one tab")
	}
	tab.noteInput(platform.MouseEvent{Kind: platform.MouseDown})
	tab.act.last = time.Now().Add(-2 * activationWindow)
	if tab.consumeActivation() {
		t.Fatal("an old activation")
	}
}

func TestPrintable(t *testing.T) {
	got := string(printable([]byte("ok \x1b[2J\x9b\u009b\x07é\xff\n")))
	if got != "ok ?[2J???é?\n" {
		t.Fatalf("%q", got)
	}
}

// HTTP authentication is answered in the browser: the tab's page loads
// after the browser's prompt, and the tab only gets the final response.
func TestTabHTTPAuth(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "alice" || p != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`<title>denied</title>`))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>welcome</title>`))
	}))
	defer srv.Close()
	w := newWatcher()
	asked := make(chan netload.AuthPrompt, 4)
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnAuth: func(_ context.Context, ap *netload.AuthPrompt) netload.AuthAnswer {
			asked <- *ap
			return netload.AuthAnswer{Username: "alice", Password: "secret", OK: true}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page after the login", func(s proto.State, _ *image.RGBA) bool { return s.Title == "welcome" })
	select {
	case ap := <-asked:
		if ap.Origin != srv.URL || ap.Realm != "test" {
			t.Fatalf("prompt %+v", ap)
		}
	default:
		t.Fatal("the browser was not asked")
	}
}
