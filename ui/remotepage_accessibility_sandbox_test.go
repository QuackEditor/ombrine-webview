//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"browser/a11y"
	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRemoteAccessibilityRestart(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<h1>Restored heading</h1>`))
	}))
	defer srv.Close()
	p, err := newRemotePage(engine.Config{Width: 300, Height: 200, Loader: netload.NewLoader()}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	m := a11y.NewHub().NewTree()
	p.SetAccessibility(m)
	p.Navigate(srv.URL)
	wait := func(what string, fn func() bool) {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for time.Now().Before(until) {
			if fn() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal(what)
	}
	wait("initial tree", func() bool { return m.Len() > 1 })
	first := p.current()
	first.Kill()
	wait("crash", p.isCrashed)
	p.Reload()
	wait("restored tree", func() bool { return p.current() != first && m.Len() > 1 })
	p.SetAccessibility(nil)
	if m.Len() != 0 {
		t.Fatal("inactive tree retained")
	}
}
