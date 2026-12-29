//go:build (linux && !android && !nogpu) || (windows && !nogpu)

// Package hostiletest runs the browser side (tabproc/host) against a
// hostile tab process: a fake tab speaking the protocol, doing what a
// compromised one could. Adapted from a review's scratch tests.
package hostiletest

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/platform/helper"
	"browser/platform/sandbox"
	"browser/tabproc"
	"browser/tabproc/broker"
	"browser/tabproc/host"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func TestMain(m *testing.M) {
	tabproc.SetMain(hostileMain) // the tab role of this test binary
	sandbox.RunIfChild()
	os.Exit(m.Run())
}

func skipUnavailable(t *testing.T) {
	t.Helper()
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
}

// The hostile tab does what the path of the URL the browser navigates
// it to says:
//
//	/silent      fetch the document, then a page navigation to /other
//	             with its authority, and report nothing
//	/notify      fetch the document, then send a fetch as a notification
//	/popup       fetch the document; on input, ask for a sandboxed popup
//	/clip        fetch the document, copy and read the clipboard at once;
//	             on a key press, read five times and copy again; it
//	             reports what it got as its title
//	/clipnotify  fetch the document, then send a clipboard read as a
//	             notification
type hostile struct {
	mux   *wire.Mux
	ready chan struct{}
	mu    sync.Mutex
	url   string
	tok   uint64
	seq   uint64
	navs  chan struct{}
}

func hostileMain(c *sandbox.Child) {
	h := &hostile{ready: make(chan struct{}), navs: make(chan struct{}, 4)}
	h.mux = wire.NewMux(wire.NewMsgConn(c.Conn), h.handle, wire.MuxOptions{Workers: 1, Queue: 64})
	close(h.ready)
	if err := c.Ready(nil); err != nil {
		c.Fail(err)
	}
	go h.loop()
	<-h.mux.Done()
}

func (h *hostile) handle(m wire.Msg, r wire.Responder) {
	<-h.ready
	switch m.Kind {
	case proto.KInit, proto.KResize:
		r.Reply(m.Kind, nil)
	case proto.KNavigate:
		nv, err := proto.DecodeNavigate(m.Payload)
		if err != nil {
			return
		}
		h.mu.Lock()
		h.url, h.tok = nv.URL, nv.Token
		h.mu.Unlock()
		select {
		case h.navs <- struct{}{}:
		default:
		}
	case proto.KInput:
		h.mu.Lock()
		u := h.url
		h.mu.Unlock()
		if strings.HasSuffix(u, "/popup") {
			h.mux.Notify(proto.KOpenTab, proto.EncodeOpenTab(proto.OpenTab{URL: u + "2", Initiator: u, Sandboxed: true, SandboxAllow: "allow-scripts"}))
		}
		if strings.HasSuffix(u, "/clip") {
			if ev, err := proto.DecodeInput(m.Payload); err == nil {
				if k, ok := ev.(platform.KeyEvent); ok && k.Down {
					go func() {
						var got []string
						for range 5 {
							got = append(got, h.clipRead())
						}
						h.mux.Notify(proto.KClipWrite, proto.EncodeClipChunk("after input", true))
						h.report("reads " + strings.Join(got, ","))
					}()
				}
			}
		}
	}
}

// clipRead reads the browser's clipboard: its text or "denied".
func (h *hostile) clipRead() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, body, err := h.mux.CallStream(ctx, proto.KClipRead, nil)
	if err != nil || body == nil {
		return "denied"
	}
	defer body.Close()
	b, err := io.ReadAll(body)
	if err != nil {
		return "denied"
	}
	return string(b)
}

// report tells the test something, as the page's title.
func (h *hostile) report(s string) {
	h.mu.Lock()
	h.seq++
	seq := h.seq
	h.mu.Unlock()
	h.mux.Notify(proto.KState, proto.EncodeState(proto.State{Title: s}, seq))
}

// fetch makes a request through the browser and returns the document ID
// of the response (0 if none).
func (h *hostile) fetch(q broker.NetRequest) (uint64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, body, err := h.mux.CallStream(ctx, proto.KFetch, proto.EncodeRequest(q))
	if err != nil {
		return 0, err
	}
	defer body.Close()
	var n [4]byte
	if _, err := io.ReadFull(body, n[:]); err != nil {
		return 0, err
	}
	hb := make([]byte, binary.LittleEndian.Uint32(n[:]))
	if _, err := io.ReadFull(body, hb); err != nil {
		return 0, err
	}
	resp, _, err := proto.DecodeHead(hb)
	if err != nil {
		return 0, err
	}
	io.Copy(io.Discard, body)
	return resp.Client, nil
}

func (h *hostile) loop() {
	for range h.navs {
		h.mu.Lock()
		u, tok := h.url, h.tok
		h.mu.Unlock()
		client, err := h.fetch(broker.NetRequest{URL: u, Dest: netload.DestDocument, Mode: "navigate", Credentials: "include", NavToken: tok})
		if err != nil {
			continue
		}
		switch {
		case strings.HasSuffix(u, "/silent"):
			other := strings.TrimSuffix(u, "/silent") + "/other"
			h.fetch(broker.NetRequest{URL: other, Client: broker.DocID(client), Dest: netload.DestDocument, Mode: "navigate", Credentials: "include"})
		case strings.HasSuffix(u, "/clip"):
			h.mux.Notify(proto.KClipWrite, proto.EncodeClipChunk("unprompted", true))
			h.report("first " + h.clipRead())
		case strings.HasSuffix(u, "/clipnotify"):
			h.mux.Notify(proto.KClipRead, nil)
		case strings.HasSuffix(u, "/notify"):
			h.mux.Notify(proto.KFetch, proto.EncodeRequest(broker.NetRequest{URL: u, Client: broker.DocID(client), Mode: "no-cors", Credentials: "include"}))
		}
	}
}

func server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>x</title>"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A commit the tab does not report still reaches the browser's UI.
func TestSilentCommitReported(t *testing.T) {
	skipUnavailable(t)
	srv := server(t)
	commits := make(chan string, 4)
	var tab *host.Tab
	ready := make(chan struct{})
	tab, err := host.Start(host.Options{W: 64, H: 64, Loader: netload.NewLoader(), OnCommit: func() {
		<-ready
		commits <- tab.URL()
	}})
	if err != nil {
		t.Fatal(err)
	}
	close(ready)
	defer tab.Close()
	tab.Navigate(srv.URL + "/silent")
	want := srv.URL + "/other"
	deadline := time.After(10 * time.Second)
	for {
		select {
		case u := <-commits:
			if u == want {
				return
			}
		case <-deadline:
			t.Fatalf("no commit report for %s (tab at %s)", want, tab.URL())
		}
	}
}

// A fetch sent as a notification is a protocol violation: the tab ends.
func TestFetchNotificationKillsTab(t *testing.T) {
	skipUnavailable(t)
	srv := server(t)
	tab, err := host.Start(host.Options{W: 64, H: 64, Loader: netload.NewLoader()})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/notify")
	deadline := time.Now().Add(10 * time.Second)
	for tab.Exit().Reason == host.ExitRunning {
		if time.Now().After(deadline) {
			t.Fatal("the tab survived a fetch notification")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e := tab.Exit(); e.Reason != host.ExitViolation {
		t.Fatalf("exit %+v", e)
	}
}

// A tab's claim that its popup is sandboxed (which would run it in the
// browser process) is refused.
func TestSandboxedPopupRefused(t *testing.T) {
	skipUnavailable(t)
	srv := server(t)
	opened := make(chan host.OpenTab, 1)
	tab, err := host.Start(host.Options{W: 64, H: 64, Loader: netload.NewLoader(), OnOpenTab: func(r host.OpenTab) { opened <- r }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/popup")
	deadline := time.Now().Add(10 * time.Second)
	for tab.URL() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	tab.SendInput(platform.MouseEvent{X: 1, Y: 1, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	select {
	case r := <-opened:
		t.Fatalf("sandboxed popup opened: %+v", r)
	case <-time.After(time.Second):
	}
}

type clip struct {
	mu     sync.Mutex
	text   string
	writes []string
}

func (c *clip) ReadClipboard() (string, error) { c.mu.Lock(); defer c.mu.Unlock(); return c.text, nil }
func (c *clip) WriteClipboard(s string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes = append(c.writes, s)
	return nil
}

// The browser decides a tab's clipboard use from its own records, not
// the tab's: no copy or read without the user, one paste shortcut
// allows a few reads, and the profile's clipboard-read decision allows
// reads without one.
func TestClipboardGates(t *testing.T) {
	skipUnavailable(t)
	srv := server(t)
	for _, allowed := range []bool{false, true} {
		c := &clip{text: "secret"}
		titles := make(chan string, 8)
		tab, err := host.Start(host.Options{W: 64, H: 64, Loader: netload.NewLoader(), Clipboard: c,
			ClipboardRead: func() bool { return allowed },
			OnState:       func(s proto.State) { titles <- s.Title }})
		if err != nil {
			t.Fatal(err)
		}
		next := func() string {
			select {
			case s := <-titles:
				return s
			case <-time.After(10 * time.Second):
				t.Fatal("no report")
			}
			return ""
		}
		tab.Navigate(srv.URL + "/clip")
		want := "first denied"
		if allowed {
			want = "first secret"
		}
		if got := next(); got != want {
			t.Fatalf("allowed=%v: %q, want %q", allowed, got, want)
		}
		tab.SendInput(platform.KeyEvent{Key: "v", Mods: platform.ModCtrl, Down: true})
		want = "reads secret,secret,secret,secret,denied"
		if allowed {
			want = "reads secret,secret,secret,secret,secret"
		}
		if got := next(); got != want {
			t.Fatalf("allowed=%v: %q, want %q", allowed, got, want)
		}
		time.Sleep(200 * time.Millisecond)
		c.mu.Lock()
		writes := strings.Join(c.writes, ",")
		c.mu.Unlock()
		if writes != "after input" {
			t.Fatalf("writes %q, want only the one after the key press", writes)
		}
		tab.Close()
	}

	tab, err := host.Start(host.Options{W: 64, H: 64, Loader: netload.NewLoader(), Clipboard: &clip{}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/clipnotify")
	deadline := time.Now().Add(10 * time.Second)
	for tab.Exit().Reason == host.ExitRunning && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if e := tab.Exit(); e.Reason != host.ExitViolation {
		t.Fatalf("clipboard read as a notification: exit %+v", e)
	}
}
