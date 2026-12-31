//go:build linux && !android && !nogpu

package ui

import (
	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"browser/platform/sandbox"
	"browser/profile"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRemoteOpaqueCommitReplacesHardwareProcess(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	if sandbox.AvailableHardwareCaps(sandbox.GPU) == 0 {
		t.Skip("no GPU backend")
	}
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "off")
	prof := profile.OpenInMemory()
	defer prof.Close()
	engine.SetGPUPermission(prof.PermissionPrefs(), "127.0.0.1", profile.ToggleAllow)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Write([]byte("<title>opaque</title>"))
	}))
	defer srv.Close()
	p, err := newRemotePage(engine.Config{Profile: prof, Loader: netload.NewLoader(), Width: 100, Height: 100}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Navigate(srv.URL + "/")
	wait := func() {
		t.Helper()
		until := time.Now().Add(15 * time.Second)
		for time.Now().Before(until) {
			cur := p.current()
			if cur != nil && cur.URL() == srv.URL+"/" && cur.HardwarePolicy() == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("opaque response did not commit into strict process")
	}
	wait()
	old := p.current()
	p.Reload()
	wait()
	if p.current() != old {
		t.Fatal("opaque reload widened/replaced the strict process")
	}
}
