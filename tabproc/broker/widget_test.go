package broker

import (
	"context"
	"testing"

	"browser/netload"
	"browser/profile"
	"browser/profile/widgets"
)

func TestWidgetBroker(t *testing.T) {
	prof := profile.OpenInMemory()
	defer prof.Close()
	l := prof.NewLoader()
	s, _ := prof.Widgets()
	w, err := s.InstallLibrary("example", "Example", widgets.Online, []string{"https://api.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("<p>hi</p>")}}); err != nil {
		t.Fatal(err)
	}
	u, _ := netload.ParseURL(w.ID.Origin() + "/")
	if NewNet(nil, l).IssueNavToken(u) != 0 {
		t.Fatal("web process issued an app grant")
	}
	n, _, err := NewWidgetNet(l, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := NetRequest{Mode: "navigate", Credentials: "include", URL: u.String(), NavToken: n.IssueNavToken(u), Dest: netload.DestDocument}
	resp, _, err := n.Do(context.Background(), req)
	if err != nil || resp.Client == 0 {
		t.Fatal("commit", err)
	}
	q := NetRequest{Client: DocID(resp.Client), URL: "https://api.example/data", Mode: "cors", Credentials: "include"}
	load, err := n.Build(q)
	if err != nil || load.Credentials != netload.CredentialsOmit || !load.NoReferrer || load.TopLevel.Host != u.Host {
		t.Fatal("app request", err)
	}
	q.Dest = netload.DestScript
	if _, err := n.Build(q); err == nil {
		t.Fatal("remote script permitted")
	}
	q.Dest = netload.DestEmpty
	q.URL = "https://other.example/"
	if _, err := n.Build(q); err == nil {
		t.Fatal("unknown server permitted")
	}
	if err := prof.DeleteWidget(w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallLibrary("example", "Example", widgets.Offline, nil); err != nil {
		t.Fatal(err)
	}
	if n.IssueNavToken(u) != 0 {
		t.Fatal("stale process accepted after reinstall")
	}
}

// An app's WebSocket server (wss:) is checked as such, not as the
// handshake's https URL: approved alone it suffices, and only it.
func TestWidgetWebSocketServer(t *testing.T) {
	prof := profile.OpenInMemory()
	defer prof.Close()
	l := prof.NewLoader()
	s, _ := prof.Widgets()
	w, err := s.InstallLibrary("example", "Example", widgets.Online, []string{"wss://api.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("ok")}}); err != nil {
		t.Fatal(err)
	}
	n, _, err := NewWidgetNet(l, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := netload.ParseURL(w.ID.Origin() + "/")
	r, _, err := n.Do(context.Background(), NetRequest{URL: u.String(), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument, NavToken: n.IssueNavToken(u)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.WebSocketRequest(DocID(r.Client), "wss://api.example/socket", nil); err != nil {
		t.Fatal("approved wss server refused:", err)
	}
	if _, err := n.WebSocketRequest(DocID(r.Client), "wss://other.example/socket", nil); err == nil {
		t.Fatal("unapproved wss server permitted")
	}
	if _, err := n.Build(NetRequest{Client: DocID(r.Client), URL: "https://api.example/x", Mode: "cors", Credentials: "include"}); err == nil {
		t.Fatal("a wss approval permitted https fetches")
	}
}
