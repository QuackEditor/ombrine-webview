package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"browser/internal/origin"
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// A download from an opaque document (CSP sandbox) goes with an opaque
// initiator and no referrer, not its URL's authority.
func TestOpaqueDownloadInitiator(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("opaque"))
	}))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL)
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	if doc, ok := n.Docs.Top(); !ok || doc.Origin != "" {
		t.Fatal("expected an opaque document", doc)
	}
	got := 0
	tab := &Tab{net: n, o: Options{OnDownload: func(d Download) {
		got++
		if !origin.FromURL(d.Initiator).IsOpaque() || !origin.FromURL(d.TopLevel).IsOpaque() || !d.NoReferrer || d.Origin != "null" {
			t.Errorf("download from an opaque document: initiator %s, top %s, no referrer %v, origin %q", d.Initiator, d.TopLevel, d.NoReferrer, d.Origin)
		}
	}}}
	tab.download(wire.Msg{Payload: proto.EncodeDownload(proto.Download{URL: srv.URL + "/secret", Initiator: srv.URL})})
	if got != 1 {
		t.Fatal("no download")
	}
}
