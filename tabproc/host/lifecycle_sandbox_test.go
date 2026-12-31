//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func lifecycleWait(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timeout: " + what)
}
func TestTabLifecycle(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>life</title><p>safe</p><script>onbeforeunload=function(e){e.preventDefault();e.returnValue='x';};</script>`))
	}))
	defer srv.Close()
	watch := newWatcher()
	dialogs := make(chan proto.Dialog, 2)
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnState: watch.onState, OnFrame: watch.onFrame, OnDialog: func(d proto.Dialog, _ <-chan struct{}) proto.DialogResult {
		dialogs <- d
		return proto.DialogResult{OK: false}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "loaded", func(s proto.State, _ *image.RGBA) bool { return s.Title == "life" && !s.Loading })
	if tab.MayPromptOnClose() {
		t.Fatal("unactivated close")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap, release, err := tab.DiscardSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if snap.URL != srv.URL+"/" && snap.URL != srv.URL {
		t.Fatal(snap)
	}
	lifecycleWait(t, "memory", func() bool { return tab.Lifecycle().Weight > 0 })
	tab.SendInput(platform.KeyEvent{Key: "a", Down: true})
	lifecycleWait(t, "activation", tab.MayPromptOnClose)
	result := make(chan bool, 1)
	tab.ConfirmClose(func(ok bool) { result <- ok })
	select {
	case d := <-dialogs:
		if d.Kind != "beforeunload" {
			t.Fatal(d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no dialog")
	}
	select {
	case ok := <-result:
		if ok {
			t.Fatal("cancel ignored")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no close result")
	}
	tab.StopOutOfMemory()
	lifecycleWait(t, "OOM error document", func() bool {
		watch.mu.Lock()
		defer watch.mu.Unlock()
		return watch.state.Title != "life" && strings.Contains(strings.ToLower(watch.state.Title), "too much memory")
	})
}
func TestTabStopsBusyScript(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>busy</title><script>setTimeout(function(){while(true){}},100)</script>`))
	}))
	defer srv.Close()
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader()})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	lifecycleWait(t, "busy script", func() bool { return tab.Lifecycle().Busy > 200*time.Millisecond })
	tab.StopScript()
	lifecycleWait(t, "idle after interruption", func() bool { return tab.Lifecycle().Busy == 0 })
	if tab.Err() != nil {
		t.Fatal(tab.Err())
	}
}
func TestTabDiscardProtectsEdits(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>edit</title><input id="x"><script>x.value='private draft'</script>`))
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnState: watch.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "loaded", func(s proto.State, _ *image.RGBA) bool { return s.Title == "edit" && !s.Loading })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, release, err := tab.DiscardSnapshot(ctx)
	release()
	if err == nil {
		t.Fatal("discarded edited form")
	}
}
