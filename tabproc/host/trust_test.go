package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func TestNavigateRefusesPrivilegedSchemes(t *testing.T) {
	tab := &Tab{}
	for _, raw := range []string{"about:settings", "about:downloads", "about:passwords", "file:///etc/passwd", "javascript:alert(1)", "blob:https://example.test/id"} {
		if err := tab.Navigate(raw); err == nil {
			t.Errorf("Navigate allowed %s", raw)
		}
		if err := tab.NavigateFrom(raw, Opener{}, ""); err == nil {
			t.Errorf("NavigateFrom allowed %s", raw)
		}
		// No transport or broker: a denied URL must never reach either.
	}
}

func TestDownloadRecordedAncestorContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("doc"))
	}))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL)
	load := func(r broker.NetRequest) broker.DocID {
		t.Helper()
		res, body, err := n.Do(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			body.Close()
		}
		return broker.DocID(res.Client)
	}
	top := load(broker.NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "include"})
	cross := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	frame := load(broker.NetRequest{URL: cross, Client: top, FrameParent: top, Dest: netload.DestIframe, Mode: "navigate", Credentials: "include"})
	leaf := load(broker.NetRequest{URL: srv.URL + "/leaf", Client: frame, FrameParent: frame, Dest: netload.DestIframe, Mode: "navigate", Credentials: "include"})
	result := make(chan Download, 1)
	tab := &Tab{net: n, o: Options{OnDownload: func(d Download) { result <- d }}}
	tab.download(wire.Msg{Payload: proto.EncodeDownload(proto.Download{URL: srv.URL + "/download", Initiator: srv.URL + "/leaf"})})
	var got Download
	select {
	case got = <-result:
	case <-time.After(time.Second):
		t.Fatal("no download")
	}
	if !got.CrossSiteAncestor || !got.Frame {
		t.Fatal("cross-site ancestor context lost")
	}
	doc, _ := n.Docs.Get(leaf)
	if doc.Parent != frame {
		t.Fatal("test did not create an ancestor chain")
	}
}

func TestOpenTabRefusesMalformedURLs(t *testing.T) {
	tab := &Tab{o: Options{OnOpenTab: func(OpenTab) { t.Error("malformed URL reached UI") }}}
	for _, raw := range []string{"https:bank.example", "http:///bank.example", "about:settings", "https://user:pass@bank.example/"} {
		tab.noteInput(platform.KeyEvent{Down: true})
		tab.openTab(wire.Msg{Payload: proto.EncodeOpenTab(proto.OpenTab{URL: raw})})
	}
}
