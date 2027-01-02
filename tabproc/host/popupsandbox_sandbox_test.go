//go:build linux

package host

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/profile"
	"browser/tabproc/proto"
)

// TestSandboxedPopupTab: a tab started with a popup's sandbox keeps it on
// both sides: its engine gives the document an opaque origin (no storage)
// and the broker records it opaque, with downloads blocked; with
// allow-same-origin the document keeps its origin.
func TestSandboxedPopupTab(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>popup</title>`))
	}))
	defer srv.Close()
	const probe = `(function(){var s;try{localStorage.setItem('k','v');s='ok'}catch(e){s=e.name}return [self.origin,s]})()`
	for _, tc := range []struct {
		allow      string
		origin     string
		storage    string
		brokerOpen bool // the broker's record keeps the origin
	}{
		{"allow-scripts", "null", "SecurityError", false},
		{"allow-scripts allow-same-origin", srv.URL, "ok", true},
	} {
		w := newWatcher()
		tab, err := Start(Options{W: 300, H: 200, Loader: netload.NewLoader(), Profile: profile.OpenInMemory(), Scripting: true, Bench: true,
			Sandbox: engine.Sandbox{On: true, Allow: tc.allow}, OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
		if err != nil {
			t.Fatal(err)
		}
		tab.Navigate(srv.URL + "/")
		w.until(t, "popup", func(s proto.State, _ *image.RGBA) bool { return s.Title == "popup" })
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		raw, err := tab.BenchEval(ctx, probe)
		cancel()
		var got []string
		if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 2 {
			t.Fatalf("%s: probe %s %v", tc.allow, raw, err)
		}
		if got[0] != tc.origin || got[1] != tc.storage {
			t.Errorf("%s: origin %q storage %q, want %q %q", tc.allow, got[0], got[1], tc.origin, tc.storage)
		}
		top, ok := tab.net.Docs.Top()
		if !ok || (top.Origin != "") != tc.brokerOpen || top.Sandbox == tc.brokerOpen || !top.DownloadsBlocked || !top.ModalsBlocked {
			t.Errorf("%s: broker record %+v", tc.allow, top)
		}
		tab.Close()
	}
}
