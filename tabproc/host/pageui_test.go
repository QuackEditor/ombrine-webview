package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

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
		w.Header().Set("Content-Security-Policy", "sandbox allow-downloads")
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
	got := make(chan struct{}, 1)
	tab := &Tab{net: n, o: Options{OnDownload: func(d Download) {
		defer func() { got <- struct{}{} }()
		if !origin.FromURL(d.Initiator).IsOpaque() || !origin.FromURL(d.TopLevel).IsOpaque() || !d.NoReferrer || d.Origin != "null" {
			t.Errorf("download from an opaque document: initiator %s, top %s, no referrer %v, origin %q", d.Initiator, d.TopLevel, d.NoReferrer, d.Origin)
		}
	}}}
	tab.download(wire.Msg{Payload: proto.EncodeDownload(proto.Download{URL: srv.URL + "/secret", Initiator: srv.URL})})
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("no download")
	}
}

// A download or new tab from a document the browser cannot place (an
// about:blank or srcdoc frame) acts as an opaque document, not as the
// top-level one; the top document after a fragment change is still it.
func TestUnplacedInitiatorOpaque(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("top"))
	}))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL + "/page")
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	tab := &Tab{net: n}
	for claimed, opaque := range map[string]bool{
		"about:blank": true, "about:srcdoc": true, "https://elsewhere.example/": true,
		srv.URL + "/page": false, srv.URL + "/page#x": false, srv.URL + "/pushed": false, "": false,
	} {
		d, ok := tab.doc(claimed)
		if !ok || (d.Origin == "") != opaque {
			t.Errorf("%q: origin %q (opaque wanted: %v)", claimed, d.Origin, opaque)
		}
	}
}

// A download from a tab is what a link or form sends: no JSON POST, no
// PUT, no body on a GET (each would need a CORS preflight). From Sol's
// and agy's reviews.
func TestDownloadRequestShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("top"))
	}))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL + "/")
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	got := make(chan Download, 4)
	tab := &Tab{net: n, o: Options{OnDownload: func(d Download) { got <- d }}}
	send := func(d proto.Download) {
		d.Initiator = u.String()
		b := proto.EncodeDownload(d)
		if _, err := proto.DecodeDownload(b); err != nil {
			return // the protocol refuses it already (the tab would be killed)
		}
		tab.download(wire.Msg{Payload: b})
	}
	send(proto.Download{URL: "https://victim.example/api", Method: "POST", ContentType: "application/json", Body: []byte(`{}`)})
	send(proto.Download{URL: "https://victim.example/api", Method: "PUT"})
	send(proto.Download{URL: "https://victim.example/api", Body: []byte("x"), ContentType: "text/plain"})
	send(proto.Download{URL: "https://user:pw@victim.example/f"})
	select {
	case d := <-got:
		t.Fatalf("forwarded: %+v", d)
	case <-time.After(50 * time.Millisecond):
	}
	send(proto.Download{URL: "https://victim.example/f.zip"})
	send(proto.Download{URL: "https://victim.example/form", Method: "POST", ContentType: "application/x-www-form-urlencoded", Body: []byte("a=1")})
	post := false
	for range 2 {
		select {
		case d := <-got:
			post = post || d.Method == "POST"
		case <-time.After(time.Second):
			t.Fatal("missing legitimate download")
		}
	}
	if !post {
		t.Fatal("POST missing")
	}
}
