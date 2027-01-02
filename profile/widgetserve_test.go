package profile

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"browser/netload"
	"browser/profile/widgets"
)

func TestServeWidget(t *testing.T) {
	p := OpenInMemory()
	s, _ := p.Widgets()
	w, err := s.Create("Rain", widgets.Online, []string{"https://api.example", "wss://live.example"}, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{
		"index.html":    []byte("<!doctype html><p>hi"),
		"js/app.js":     []byte("1"),
		"data/blob.xyz": []byte("?"),
	}}); err != nil {
		t.Fatal(err)
	}
	l := p.NewLoader()
	base := w.ID.Origin()
	get := func(path, method string, init string) (*netload.Response, error) {
		t.Helper()
		u, _ := url.Parse(base + path)
		req := netload.Request{URL: u, Method: method, Dest: netload.DestDocument}
		if init != "" {
			req.Initiator, _ = url.Parse(init)
			req.Dest = netload.DestEmpty
		}
		return l.Fetch(context.Background(), req)
	}
	r, err := get("/", "GET", "")
	if err != nil || r.Status != 200 || string(r.Body) != "<!doctype html><p>hi" || r.ContentType != "text/html" {
		t.Fatalf("start page: %v %+v", err, r)
	}
	csp := r.Header.Get("Content-Security-Policy")
	for _, want := range []string{"connect-src 'self' https://api.example wss://live.example", "img-src 'self' data: blob: https://api.example;", "script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval';", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval' https") {
		t.Error("servers in script-src")
	}
	if r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("no nosniff")
	}
	if r, err := get("/js/app.js", "GET", base+"/"); err != nil || r.ContentType != "text/javascript" {
		t.Fatalf("script: %v %+v", err, r)
	}
	if r, err := get("/data/blob.xyz", "GET", base+"/"); err != nil || r.ContentType != "application/octet-stream" {
		t.Fatalf("unknown type: %v %+v", err, r)
	}
	if r, err := get("/missing.png", "GET", base+"/"); err != nil || r.Status != 404 || len(r.Body) != 0 {
		t.Fatalf("missing file: %v %+v", err, r)
	}
	if r, err := get("/", "HEAD", ""); err != nil || r.Status != 200 || len(r.Body) != 0 {
		t.Fatalf("HEAD: %v %+v", err, r)
	}
	if _, err := get("/", "POST", base+"/"); err == nil {
		t.Fatal("POST served")
	}
	if _, err := get("/", "GET", "https://site.example/"); !errors.Is(err, netload.ErrWidgetBlocked) {
		t.Fatalf("web content got a widget: %v", err)
	}
	u, _ := url.Parse("app://cccccccccccccccccccccccccc/")
	if _, err := l.Fetch(context.Background(), netload.Request{URL: u, Dest: netload.DestDocument}); err == nil {
		t.Fatal("missing widget served")
	}
	// offline widgets: no servers anywhere in the CSP
	off, _ := s.Create("Game", widgets.Offline, nil, widgets.Made)
	if c := widgetCSP(off); strings.Contains(c, "https:") || !strings.Contains(c, "connect-src 'self';") {
		t.Fatalf("offline CSP %q", c)
	}
}
