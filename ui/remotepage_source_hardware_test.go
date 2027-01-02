//go:build linux && !android && !nogpu

package ui

import (
	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"browser/profile"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestReviewViewSourceReloadEscapesToWidenedPage(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "off")
	prof := profile.OpenInMemory()
	defer prof.Close()
	engine.SetHWVideoMode(prof.Prefs(), engine.HWVideoOff)
	engine.SetGPUPermission(prof.PermissionPrefs(), "127.0.0.1", profile.ToggleAllow)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>live</title><script>document.title='script ran'</script>"))
	}))
	defer srv.Close()
	p, err := newRemotePage(engine.Config{Profile: prof, Loader: netload.NewLoader(), Width: 100, Height: 100}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Navigate("view-source:" + srv.URL + "/")
	waitSource := func(minHits int32) {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for time.Now().Before(until) {
			cur := p.current()
			if cur != nil && cur.NavigationURL() == "view-source:"+srv.URL+"/" && hits.Load() >= minHits {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("source view did not commit")
	}
	waitSource(1)
	cur := p.current()
	t.Logf("after nav: tab=%v policy=%v url=%q hits=%d", cur != nil, cur.HardwarePolicy(), cur.URL(), hits.Load())
	old := cur
	p.Reload()
	waitSource(2)
	cur = p.current()
	t.Logf("after reload: changed=%v policy=%v url=%q hits=%d", cur != old, cur.HardwarePolicy(), cur.URL(), hits.Load())
	if cur != old || cur.HardwarePolicy() != 0 {
		t.Fatalf("reload of view-source replaced strict source view: policy=%v url=%q", cur.HardwarePolicy(), cur.URL())
	}
}
