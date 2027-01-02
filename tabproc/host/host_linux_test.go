//go:build linux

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
	"browser/platform/sandbox"
	"browser/tabproc/proto"
)

// OMBRINE_TEST_REDUCED=1 runs the sandboxed tests at the reduced level
// (Landlock and seccomp without namespaces) where the full sandbox is
// unavailable, as the browser does (ui/tabsandbox.go).
func init() {
	if os.Getenv("OMBRINE_TEST_REDUCED") == "1" {
		testRequire = sandbox.Reduced
	}
}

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
	t.Logf("sandbox: %+v", tab.Strength())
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

// With ProcessNames, the tab process shows its committed page's site as
// its thread name and command line; without, neither changes.
func TestProcessNames(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>named</title>`))
	}))
	defer srv.Close()
	for _, on := range []bool{true, false} {
		w := newWatcher()
		tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, ProcessNames: on})
		if err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", tab.Pid()))
		tab.Navigate(srv.URL + "/")
		w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "named" })
		var comm, cmdline string
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			c, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", tab.Pid()))
			l, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", tab.Pid()))
			comm, cmdline = strings.TrimSpace(string(c)), strings.TrimRight(string(l), "\x00")
			if !on || comm == "127.0.0.1" && strings.HasPrefix(cmdline, "ombrine tab: 127.0.0.1") {
				break
			}
		}
		tab.Close()
		if on && (comm != "127.0.0.1" || !strings.HasPrefix(cmdline, "ombrine tab: 127.0.0.1")) {
			t.Fatalf("named: comm %q, cmdline %q", comm, cmdline)
		}
		if !on && (strings.Contains(cmdline, "ombrine tab") || cmdline != strings.TrimRight(string(before), "\x00")) {
			t.Fatalf("unnamed tab renamed: comm %q, cmdline %q", comm, cmdline)
		}
	}
}

// A tab in the Android sandbox (seccomp only, forced here), which may
// open no file once locked down, measures text with the same system
// fonts as a tab in the full sandbox: it opened them before.
func TestTabSeccompOnlyFonts(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<canvas id=c></canvas><script>
var x = document.getElementById("c").getContext("2d"), r = [];
for (var f of ["serif", "sans-serif", "monospace", "cursive"]) { x.font = "40px " + f; r.push(x.measureText("Mimic WWW iii 123").width.toFixed(1)); }
document.title = "w " + r.join(" ");
</script>`))
	}))
	defer srv.Close()
	measure := func(seccomp bool) string {
		w := newWatcher()
		o := Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState}
		if seccomp {
			o.Require, o.TestSeccompOnly = sandbox.Reduced, true
		}
		tab, err := Start(o)
		if err != nil {
			t.Fatal(err)
		}
		defer tab.Close()
		tab.Navigate(srv.URL)
		w.until(t, "the widths", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "w ") })
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.state.Title
	}
	full, sc := measure(false), measure(true)
	if full != sc {
		t.Fatalf("full sandbox %q, seccomp only %q", full, sc)
	}
	t.Log(full)
}
