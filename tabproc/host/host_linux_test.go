//go:build linux && !android && !nogpu

package host

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// killExternally ends the process as the kernel's out-of-memory killer
// would.
func killExternally(t *testing.T, pid int) {
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

func externalKillExit(e Exit) bool { return e.Code == -1 && strings.Contains(e.Status, "killed") }

// TestTabCost logs what one tab process costs after loading a small page
// (docs/tab-isolation.md: measure before fixing the process cap). It
// fails only if the tab does not load.
func TestTabCost(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>cost</title><style>body{font:16px sans-serif}</style><h1>Heading</h1><p>Some text in a paragraph.</p><script>document.title = "cost js"</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	t0 := time.Now()
	tab, err := Start(Options{W: 1280, H: 800, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	started := time.Since(t0)
	tab.Navigate(srv.URL + "/")
	w.until(t, "the scripted title", func(s proto.State, img *image.RGBA) bool { return s.Title == "cost js" && img != nil })
	loaded := time.Since(t0)
	time.Sleep(500 * time.Millisecond) // let the first paints settle
	roll, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", tab.Pid()))
	field := func(name string) string {
		for _, line := range strings.Split(string(roll), "\n") {
			if strings.HasPrefix(line, name+":") {
				return strings.TrimSpace(strings.TrimPrefix(line, name+":"))
			}
		}
		return "?"
	}
	t.Logf("1280x800 tab: start %v, loaded+painted %v; Rss %s, Pss %s, Private_Dirty %s (shared frame memory counts when touched)",
		started.Round(time.Millisecond), loaded.Round(time.Millisecond), field("Rss"), field("Pss"), field("Private_Dirty"))
	// Hidden and trimmed, as a background tab.
	tab.SetVisible(false)
	tab.Trim(true)
	time.Sleep(time.Second)
	roll, _ = os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", tab.Pid()))
	t.Logf("hidden and trimmed: Rss %s, Pss %s, Private_Dirty %s", field("Rss"), field("Pss"), field("Private_Dirty"))
	// Shown again: it repaints.
	w.mu.Lock()
	w.img = nil
	w.mu.Unlock()
	tab.SetVisible(true)
	w.until(t, "a frame after showing", func(_ proto.State, img *image.RGBA) bool { return img != nil })
}
