//go:build linux

package host

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/platform/helper"
	"browser/platform/sandbox"
	"browser/tabproc/proto"
)

func waitSpare(t *testing.T, want bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for SpareRunning() != want {
		if time.Now().After(deadline) {
			t.Fatalf("spare running: want %v", want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSpareProcess: a tab the spare matches adopts it (no start wait),
// the next spare follows, a tab that needs another process starts its
// own, and DisableSpare drops the spare.
func TestSpareProcess(t *testing.T) {
	skipUnavailable(t)
	req := testRequire
	if req == sandbox.None {
		req = sandbox.Full
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>spare</title>`))
	}))
	defer srv.Close()
	EnableSpare(req, false)
	defer DisableSpare()
	waitSpare(t, true)
	spare.mu.Lock()
	sparePid := spare.p.Pid
	spare.mu.Unlock()
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", sparePid)); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "Rss:") || strings.HasPrefix(l, "Pss:") || strings.HasPrefix(l, "Private_Dirty:") {
				t.Logf("idle spare %s", strings.Join(strings.Fields(l), " "))
			}
		}
	}

	t0 := time.Now()
	w := newWatcher()
	tab, err := Start(Options{W: 400, H: 300, Loader: netload.NewLoader(), Require: req, OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(t0)
	defer tab.Close()
	if tab.Pid() != sparePid {
		t.Fatalf("tab did not adopt the spare: pid %d, spare %d", tab.Pid(), sparePid)
	}
	t.Logf("start with the spare: %v", took)
	tab.Navigate(srv.URL + "/")
	w.until(t, "the title", func(s proto.State, _ *image.RGBA) bool { return s.Title == "spare" })
	waitSpare(t, true) // the next spare

	// Another level: not the spare.
	other := sandbox.Reduced
	if req == sandbox.Reduced {
		other = sandbox.Full
	}
	if _, why := helperAvailable(other); why == "" {
		spare.mu.Lock()
		next := spare.p.Pid
		spare.mu.Unlock()
		tab2, err := Start(Options{W: 400, H: 300, Loader: netload.NewLoader(), Require: other, ExactLevel: true})
		if err != nil {
			t.Fatal(err)
		}
		if tab2.Pid() == next {
			t.Fatal("a tab at another level took the spare")
		}
		tab2.Close()
	}

	DisableSpare()
	if SpareRunning() {
		t.Fatal("spare still running after DisableSpare")
	}
}

func helperAvailable(l sandbox.Level) (helper.Mode, string) {
	if l == sandbox.Reduced {
		return helper.ReducedAvailable()
	}
	return helper.Available(false)
}
