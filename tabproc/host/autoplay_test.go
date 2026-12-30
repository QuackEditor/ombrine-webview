package host

// Unit tests of the browser's autoplay gate (autoplay.go), with the
// broker's records but no tab process. Adapted from review scratch
// tests.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

// gateTab is a Tab with only the records the gate reads.
func gateTab(mode uint8, capture func(string) (uint8, uint8)) *Tab {
	return &Tab{o: Options{AutoplayMode: func(string) uint8 { return mode }, CaptureDecision: capture},
		net: broker.NewNet(nil, netload.NewLoader())}
}

// commitDoc commits a top-level document from srv in tab's records.
func commitDoc(t *testing.T, tab *Tab, srv *httptest.Server) {
	t.Helper()
	u, _ := url.Parse(srv.URL + "/")
	_, body, err := tab.net.Do(context.Background(), broker.NetRequest{URL: u.String(), Method: "GET", Dest: netload.DestDocument,
		Mode: "navigate", Credentials: "include", NavToken: tab.net.IssueNavToken(u)})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	tab.autoplayCommitted()
}

func docServer(t *testing.T, csp string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if csp != "" {
			w.Header().Set("Content-Security-Policy", csp)
		}
		w.Write([]byte("<!doctype html>"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// An opaque top-level document (data:, about:blank, a CSP sandbox)
// plays after the user's input in it, as any other.
func TestAutoplayGateOpaque(t *testing.T) {
	tab := gateTab(proto.AutoplayStandard, nil)
	if tab.soundAllowed() {
		t.Fatal("sound before any document")
	}
	if _, err := tab.net.CommitLocal(); err != nil {
		t.Fatal(err)
	}
	tab.autoplayCommitted()
	if tab.soundAllowed() {
		t.Fatal("sound before input")
	}
	time.Sleep(2 * time.Millisecond)
	tab.autoplayMediaAction("play")
	if !tab.soundAllowed() {
		t.Fatal("a local document silent after the OS controls' play")
	}

	tab = gateTab(proto.AutoplayBlockAll, nil)
	commitDoc(t, tab, docServer(t, "sandbox allow-scripts"))
	if tab.soundAllowed() {
		t.Fatal("sound before input")
	}
	time.Sleep(2 * time.Millisecond)
	tab.activated()
	if !tab.soundAllowed() {
		t.Fatal("a sandboxed document silent after a click")
	}
}

// The camera and microphone exemption follows the stored decisions
// while the document stays (a revoked one closes it), and a grant for
// this time opens it.
func TestAutoplayGateCalls(t *testing.T) {
	allowed := true
	tab := gateTab(proto.AutoplayBlockAll, func(string) (uint8, uint8) {
		if allowed {
			return proto.DecisionAllow, proto.DecisionBlock
		}
		return proto.DecisionBlock, proto.DecisionBlock
	})
	commitDoc(t, tab, docServer(t, ""))
	if !tab.soundAllowed() {
		t.Fatal("stored camera allow: no exemption")
	}
	allowed = false
	tab.autoplayRefresh() // RefreshPermissions
	st := &audioOutStream{t: tab}
	if got := st.filter([]float32{0.5}); got[0] != 0 {
		t.Fatal("a revoked camera permission still lets sound through")
	}
	top, _ := tab.net.Docs.Top()
	tab.capt.mu.Lock()
	tab.capt.grant = captureGrant{doc: top.ID, microphone: true} // "allow this time"
	tab.capt.mu.Unlock()
	if !tab.soundAllowed() {
		t.Fatal("a microphone grant for this time: no exemption")
	}
}

// The Autoplay setting of a document is the one at its commit: a change
// applies from the next document (as in one process).
func TestAutoplayGateModePerDocument(t *testing.T) {
	mode := uint8(proto.AutoplayStandard)
	tab := &Tab{o: Options{AutoplayMode: func(string) uint8 { return mode }}, net: broker.NewNet(nil, netload.NewLoader())}
	commitDoc(t, tab, docServer(t, ""))
	mode = proto.AutoplayAllow
	top, _ := tab.net.Docs.Top()
	if got := tab.autoplayOf(top); got != proto.AutoplayStandard {
		t.Fatalf("mode %d sent for the same document", got)
	}
	if tab.soundAllowed() {
		t.Fatal("a later Allow opened the gate for the same document")
	}
}
