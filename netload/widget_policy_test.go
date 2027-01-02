package netload

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	offW = "app://k3vqm7xdprtuwyzbcefghjn4a5"
	onW  = "app://bbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func widgetLoader() *Loader {
	l := NewLoader()
	l.Widgets = func(o string) (WidgetInfo, bool) {
		switch o {
		case offW:
			return WidgetInfo{}, true
		case onW:
			return WidgetInfo{Online: true, Servers: []string{"https://api.example", "wss://live.example:8443"}}, true
		}
		return WidgetInfo{}, false
	}
	return l
}

func u(t *testing.T, s string) *url.URL {
	t.Helper()
	if s == "" {
		return nil
	}
	return mustURL(t, s)
}

func TestWidgetPolicy(t *testing.T) {
	l := widgetLoader()
	type c struct {
		init, top, target string
		dest              Destination
		ws                bool
		ok                bool
	}
	cases := []c{
		// a widget loads its own files, data: and its own blobs
		{offW + "/index.html", "", offW + "/a.js", DestScript, false, true},
		{offW + "/index.html", "", offW + "/b.html", DestDocument, false, true},
		{offW + "/index.html", "", "data:image/png;base64,AA==", DestImage, false, true},
		{offW + "/index.html", "", "blob:" + offW + "/2b9f1c0e-0000-4000-8000-000000000000", DestEmpty, false, true},
		{offW + "/index.html", "", "about:blank", DestIframe, false, true},
		// never another widget, never a way out
		{offW + "/index.html", "", onW + "/x", DestEmpty, false, false},
		{offW + "/index.html", "", "blob:" + onW + "/2b9f1c0e-0000-4000-8000-000000000000", DestEmpty, false, false},
		{offW + "/index.html", "", "data:text/html,hi", DestDocument, false, false},
		{offW + "/index.html", "", "https://api.example/x", DestEmpty, false, false},
		{offW + "/index.html", "", "https://api.example/", DestDocument, false, false},
		{offW + "/index.html", "", "file:///etc/passwd", DestEmpty, false, false},
		{offW + "/index.html", "", "mailto:a@example.com", DestDocument, false, false},
		// documents nested in a widget keep its limits
		{"about:blank", offW + "/index.html", "https://api.example/x", DestEmpty, false, false},
		{"blob:" + offW + "/2b9f1c0e-0000-4000-8000-000000000000", "", "https://api.example/x", DestImage, false, false},
		// online: approved origins, data and media only
		{onW + "/i.html", "", "https://api.example/forecast?city=Brest", DestEmpty, false, true},
		{onW + "/i.html", "", "https://api.example/icon.png", DestImage, false, true},
		{onW + "/i.html", "", "https://api.example/f.woff2", DestFont, false, true},
		{onW + "/i.html", "", "https://api.example/a.mp3", DestMedia, false, true},
		{onW + "/i.html", "", "wss://live.example:8443/feed", DestEmpty, true, true},
		{onW + "/i.html", "", "https://api.example/lib.js", DestScript, false, false},
		{onW + "/i.html", "", "https://api.example/s.css", DestStyle, false, false},
		{onW + "/i.html", "", "https://api.example/", DestDocument, false, false},
		{onW + "/i.html", "", "https://api.example/", DestIframe, false, false},
		{onW + "/i.html", "", "https://api.example:444/x", DestEmpty, false, false},
		{onW + "/i.html", "", "https://evil.example/x", DestEmpty, false, false},
		{onW + "/i.html", "", "http://api.example/x", DestEmpty, false, false},
		{onW + "/i.html", "", "wss://api.example/x", DestEmpty, true, false},
		{onW + "/i.html", "", "wss://live.example/feed", DestEmpty, true, false},
		{onW + "/i.html", "", "ws://live.example:8443/feed", DestEmpty, true, false},
		// a widget that isn't installed gets the offline rules
		{"app://cccccccccccccccccccccccccc/i.html", "", "https://api.example/x", DestEmpty, false, false},
		// web content never loads a widget, installed or not
		{"https://site.example/", "", offW + "/index.html", DestDocument, false, false},
		{"https://site.example/", "", "app://cccccccccccccccccccccccccc/", DestDocument, false, false},
		{"https://site.example/", "", offW + "/a.png", DestImage, false, false},
		{"https://site.example/", "", "blob:" + offW + "/2b9f1c0e-0000-4000-8000-000000000000", DestEmpty, false, true}, // a blob: URL is not app:; the blob registry checks its origin
		// the browser itself opens widgets
		{"", "", offW + "/", DestDocument, false, true},
		{"", "", offW + "/favicon.png", DestImage, false, false},
		// websites are unaffected
		{"https://site.example/", "", "https://other.example/x.js", DestScript, false, true},
	}
	for _, tc := range cases {
		err := l.checkWidget(u(t, tc.init), u(t, tc.top), u(t, tc.target), tc.dest, tc.ws)
		if (err == nil) != tc.ok {
			t.Errorf("%s -> %s (%v): err %v, want ok=%v", tc.init, tc.target, tc.dest, err, tc.ok)
		}
		if err != nil && !errors.Is(err, ErrWidgetBlocked) {
			t.Errorf("%s -> %s: error %v", tc.init, tc.target, err)
		}
	}
	// no lookup: everything gets the offline rules
	l.Widgets = nil
	if err := l.checkWidget(u(t, onW+"/i.html"), nil, u(t, "https://api.example/x"), DestEmpty, false); err == nil {
		t.Error("online without a lookup")
	}
}

// A refused load never reaches the network, and installed and missing
// widgets give the same error to web content.
func TestWidgetFetchBlockedBeforeNetwork(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	l := widgetLoader()
	l.AllowPrivateNetwork = true
	_, err := l.Fetch(context.Background(), Request{URL: u(t, srv.URL+"/x"), Initiator: u(t, offW+"/index.html"), Dest: DestEmpty})
	if !errors.Is(err, ErrWidgetBlocked) || hits.Load() != 0 {
		t.Fatalf("offline widget fetch: %v, %d hits", err, hits.Load())
	}
	_, e1 := l.Fetch(context.Background(), Request{URL: u(t, offW+"/index.html"), Initiator: u(t, "https://site.example/"), Dest: DestDocument})
	_, e2 := l.Fetch(context.Background(), Request{URL: u(t, "app://cccccccccccccccccccccccccc/index.html"), Initiator: u(t, "https://site.example/"), Dest: DestDocument})
	if e1 == nil || e2 == nil || e1.Error() != e2.Error() {
		t.Fatalf("installed %v, missing %v", e1, e2)
	}
	if _, err := l.DialWebSocket(context.Background(), WebSocketRequest{URL: u(t, strings.Replace(srv.URL, "http", "ws", 1)), Initiator: u(t, offW+"/index.html")}); !errors.Is(err, ErrWidgetBlocked) || hits.Load() != 0 {
		t.Fatalf("offline widget WebSocket: %v", err)
	}
}

// A redirect can't take a load into a widget, not even a typed
// navigation.
func TestWidgetRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, offW+"/index.html", http.StatusFound)
	}))
	defer srv.Close()
	l := widgetLoader()
	l.AllowPrivateNetwork = true
	for _, init := range []string{"", "https://site.example/"} {
		_, err := l.Fetch(context.Background(), Request{URL: u(t, srv.URL+"/go"), Initiator: u(t, init), Dest: DestDocument, Cache: CacheNoStore})
		// the generic redirect scheme check refuses it first; the widget
		// policy on each hop is the second layer
		if err == nil {
			t.Errorf("redirect into a widget (initiator %q) followed", init)
		}
	}
}

func TestWidgetNetloadOrigin(t *testing.T) {
	for in, want := range map[string]string{
		offW + "/a/b.js": offW,
		"blob:" + offW + "/2b9f1c0e-0000-4000-8000-000000000000": offW,
	} {
		if got := Origin(u(t, in)); got != want {
			t.Errorf("Origin(%q) = %q, want %q", in, got, want)
		}
	}
	for _, raw := range []string{"app://bad/", "app://" + strings.Repeat("a", 26) + ":1/", "app://u@" + strings.Repeat("a", 26) + "/"} {
		if pu, err := url.Parse(raw); err == nil && Origin(pu) != "null" {
			t.Errorf("Origin(%q) = %q", raw, Origin(pu))
		}
	}
	if !SameOrigin(u(t, offW+"/a"), u(t, offW+"/b")) || SameOrigin(u(t, offW+"/a"), u(t, onW+"/a")) {
		t.Error("SameOrigin on widgets")
	}
}

// Widgets never preconnect or prefetch DNS, even to approved servers.
func TestWidgetNoPreconnect(t *testing.T) {
	l := widgetLoader()
	for _, init := range []string{offW + "/i.html", onW + "/i.html"} {
		req := Request{URL: u(t, "https://api.example/"), Initiator: u(t, init), TopLevel: u(t, init)}
		if err := l.Preconnect(context.Background(), req); !errors.Is(err, ErrPreconnectSkipped) {
			t.Errorf("preconnect from %s: %v", init, err)
		}
		if err := l.PrefetchDNS(context.Background(), req); !errors.Is(err, ErrPreconnectSkipped) {
			t.Errorf("DNS prefetch from %s: %v", init, err)
		}
		// also when the partition is a website's (an embedded document)
		req.TopLevel = u(t, "https://site.example/")
		if err := l.Preconnect(context.Background(), req); !errors.Is(err, ErrPreconnectSkipped) {
			t.Errorf("preconnect from %s in a website partition: %v", init, err)
		}
	}
}
