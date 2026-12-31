//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRemoteDesktopRestart(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	uas := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case uas <- r.UserAgent():
		default:
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>restart</title>`))
	}))
	defer srv.Close()
	p, e := newRemotePage(engine.Config{Width: 360, Height: 500, MobileViewport: true, Loader: netload.NewLoader()}, false, false)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	p.SetDesktopSite(true)
	p.Navigate(srv.URL)
	take := func() {
		t.Helper()
		select {
		case ua := <-uas:
			if ua != netload.DesktopSiteUA() {
				t.Fatalf("UA %q", ua)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no request")
		}
	}
	take()
	old := p.current()
	old.Kill()
	select {
	case <-old.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("old process alive")
	}
	p.restart(srv.URL, nil)
	take()
	if !p.DesktopSite() {
		t.Fatal("desktop setting lost at restart")
	}
}
