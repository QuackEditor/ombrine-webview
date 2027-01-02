//go:build linux && !android && !nogpu

package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/platform/helper"
	"browser/platform/sandbox"
	"browser/profile"
)

// Revoking the GPU permission of a site whose frame is already loaded in
// a GPU process replaces the process, even though the top site keeps its
// permission: no frame of a site without the permission stays there.
// (From a review reproduction by Sol 6.1.)
func TestRevokedFrameLeavesGPUProcess(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	if sandbox.AvailableHardwareCaps(sandbox.GPU) == 0 {
		t.Skip("no GPU")
	}
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "off")
	prof := profile.OpenInMemory()
	defer prof.Close()
	engine.SetGPUPermission(prof.PermissionPrefs(), "127.0.0.1", profile.ToggleAllow)
	engine.SetGPUPermission(prof.PermissionPrefs(), "localhost", profile.ToggleAllow)
	var frameURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/frame" {
			fmt.Fprint(w, `<script>let n=0;setInterval(()=>parent.postMessage('child-'+(++n),'*'),100)</script>`)
			return
		}
		fmt.Fprintf(w, `<script>onmessage=e=>document.title=e.data</script><iframe src="%s"></iframe>`, frameURL)
	}))
	defer srv.Close()
	frameURL = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/frame"
	titles := make(chan string, 100)
	p, err := newRemotePage(engine.Config{Profile: prof, Loader: netload.NewLoader(), Width: 100, Height: 100, ScriptingEnabled: true,
		OnTitle: func(s string) {
			select {
			case titles <- s:
			default:
			}
		}}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Navigate(srv.URL)
	deadline := time.After(15 * time.Second)
	for ready := false; !ready; {
		select {
		case title := <-titles:
			ready = strings.HasPrefix(title, "child-")
		case <-deadline:
			t.Fatal("the frame never ran")
		}
	}
	old := p.current()
	if old.HardwarePolicy()&sandbox.GPU == 0 {
		t.Fatal("not a GPU process")
	}
	engine.SetGPUPermission(prof.PermissionPrefs(), "localhost", profile.ToggleBlock)
	p.permissionsChanged(prof.PermissionPrefs())
	until := time.Now().Add(10 * time.Second)
	for p.current() == old && time.Now().Before(until) {
		time.Sleep(20 * time.Millisecond)
	}
	if p.current() == old {
		t.Fatal("the revoked frame stayed in the GPU process")
	}
	time.Sleep(time.Second) // the reloaded page tries its frame again
	if c := p.current(); c != nil && c.ResidentHardwareMismatch() {
		t.Fatal("the new process holds the revoked frame")
	}
}
