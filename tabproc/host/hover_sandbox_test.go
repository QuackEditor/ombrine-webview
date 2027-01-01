//go:build linux

package host

import (
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// TestHoverStatus moves the pointer over links in a tab process: each
// move reports the link under the pointer (State.Status) and reaches the
// next frame. The log gives the input-to-frame latency (perfbench
// amazon-search "hover results" measures the same on a real page).
func TestHoverStatus(t *testing.T) {
	skipUnavailable(t)
	var b strings.Builder
	b.WriteString(`<!doctype html><title>hover</title><style>body{margin:0}a{display:block;height:40px}a:hover{color:red;text-decoration:underline}</style>`)
	for i := range 20 {
		fmt.Fprintf(&b, `<a href="/p%d">link %d</a>`, i, i)
	}
	page := b.String()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(page))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 800, H: 900, Loader: netload.NewLoader(), Scripting: true, Bench: true, OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the title", func(s proto.State, _ *image.RGBA) bool { return s.Title == "hover" })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	const frame = `new Promise(function(r){requestAnimationFrame(function(){setTimeout(function(){r(1)},0)})})`
	if _, err := tab.BenchEval(ctx, frame); err != nil {
		t.Fatal(err)
	}
	var lat []time.Duration
	for i := range 10 {
		t0 := time.Now()
		tab.SendInput(platform.MouseEvent{X: 30, Y: 20 + 40*i, Kind: platform.MouseMove})
		if _, err := tab.BenchEval(ctx, frame); err != nil {
			t.Fatal(err)
		}
		lat = append(lat, time.Since(t0))
		want := fmt.Sprintf("%s/p%d", srv.URL, i)
		w.until(t, "status "+want, func(s proto.State, _ *image.RGBA) bool { return s.Status == want })
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	t.Logf("pointer move to frame: p50 %v, max %v", lat[len(lat)/2], lat[len(lat)-1])
}
