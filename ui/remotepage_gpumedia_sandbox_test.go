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

func TestRemoteHardwareGrantReplacesProcess(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	if sandbox.AvailableHardwareCaps(sandbox.GPU) == 0 {
		t.Skip("no tab GPU backend")
	}
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "")
	prof := profile.OpenInMemory()
	defer prof.Close()
	engine.SetHWVideoMode(prof.Prefs(), engine.HWVideoOff)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>policy</title>"))
	}))
	defer srv.Close()
	p, err := newRemotePage(engine.Config{Profile: prof, Loader: netload.NewLoader(), Width: 100, Height: 100}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Navigate(srv.URL)
	wait := func(what string, cond func() bool) {
		t.Helper()
		until := time.Now().Add(15 * time.Second)
		for time.Now().Before(until) {
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(what)
	}
	wait("initial commit", func() bool { return p.current().URL() == srv.URL+"/" || p.current().URL() == srv.URL })
	old := p.current()
	if old.HardwarePolicy() != 0 {
		t.Fatal("initial process not strict")
	}
	engine.SetGPUPermission(prof.PermissionPrefs(), "127.0.0.1", profile.ToggleAllow)
	wait("grant did not replace process", func() bool {
		return p.current() != old && p.current().HardwarePolicy() == sandbox.GPU && p.current().URL() != ""
	})
	allowed := p.current()
	engine.SetGPUPermission(prof.PermissionPrefs(), "127.0.0.1", profile.ToggleBlock)
	wait("revocation did not replace process", func() bool {
		return p.current() != allowed && p.current().HardwarePolicy() == 0 && p.current().URL() != ""
	})
}
