//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/platform"
	"browser/platform/helper"
)

// A restarted tab process takes the window focus the page last got.
func TestRemoteFocusRestart(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>-</title><script>
setInterval(() => { document.title = document.hasFocus() ? "focused" : "blurred" }, 20)
</script>`))
	}))
	defer srv.Close()
	var title atomic.Value
	title.Store("")
	p, err := newRemotePage(engine.Config{Width: 200, Height: 100, ScriptingEnabled: true, Loader: netload.NewLoader(),
		OnTitle: func(s string) { title.Store(s) }}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	wait := func(want string) {
		t.Helper()
		waitUntil(t, "title "+want, func() bool { return title.Load() == want })
	}
	p.Navigate(srv.URL)
	wait("focused")
	p.SendInput(platform.FocusEvent{Focused: false})
	wait("blurred")
	old := p.current()
	old.Kill()
	select {
	case <-old.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("old process alive")
	}
	title.Store("")
	p.restart(srv.URL, nil)
	wait("blurred")
	p.SendInput(platform.FocusEvent{Focused: true})
	wait("focused")
}
