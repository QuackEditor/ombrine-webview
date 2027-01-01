//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// TestBenchEvalOnlyInBenchTabs: a tab started without Options.Bench (every
// browser tab) refuses benchmark scripts, at the host and at the tab even
// when the message is sent directly; a benchmark tab runs them.
func TestBenchEvalOnlyInBenchTabs(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>bench</title><script>window.answer = 6 * 7</script>`))
	}))
	defer srv.Close()
	for _, bench := range []bool{false, true} {
		w := newWatcher()
		tab, err := Start(Options{W: 200, H: 100, Loader: netload.NewLoader(), Scripting: true, Bench: bench, OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
		if err != nil {
			t.Fatal(err)
		}
		if err := tab.Navigate(srv.URL + "/"); err != nil {
			t.Fatal(err)
		}
		w.until(t, "the title", func(s proto.State, _ *image.RGBA) bool { return s.Title == "bench" })
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		v, err := tab.BenchEval(ctx, "window.answer")
		if !bench {
			if err == nil {
				t.Fatalf("a browser tab ran a benchmark script: %s", v)
			}
			// the tab itself refuses too (as if the host check were gone)
			if _, err := tab.mux.Call(ctx, proto.KBenchEval, []byte("window.answer")); err == nil || !strings.Contains(err.Error(), "not a benchmark tab") {
				t.Fatalf("tab answered a benchmark script: %v", err)
			}
			if _, err := tab.mux.Call(ctx, proto.KBenchLoop, nil); err == nil {
				t.Fatal("tab answered a benchmark loop query")
			}
		} else {
			if err != nil || string(v) != "42" {
				t.Fatalf("bench eval: %s %v", v, err)
			}
			if tid, err := tab.BenchLoopThread(ctx); err != nil || tid <= 0 && runtime.GOOS == "linux" {
				t.Fatalf("loop thread: %d %v", tid, err)
			}
			if _, err := tab.BenchEval(ctx, "Promise.reject(new Error('no'))"); err == nil || !strings.Contains(err.Error(), "no") {
				t.Fatalf("rejection: %v", err)
			}
		}
		cancel()
		tab.Close()
	}
}
