package broker

import (
	"browser/contentblock"
	"browser/netload"
	"browser/profile"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPrivacyBrokerTierAndScope(t *testing.T) {
	d := NewDocs()
	n := NewNet(d, netload.NewLoader())
	u := func(s string) *url.URL { v, _ := url.Parse(s); return v }
	id, _ := d.add(Doc{URL: u("https://www.example.com/"), Origin: "https://www.example.com"})
	fid, _ := d.add(Doc{URL: u("https://other.org/"), Parent: id, Origin: "https://other.org"})
	top, _ := d.Get(id)
	frame, _ := d.Get(fid)
	tier := profile.JSBlocked
	n.SiteJSTier = func(*url.URL) profile.JSTier { return tier }
	if n.ScriptAllowed(top, u("https://www.example.com/x"), netload.DestScript) {
		t.Fatal("blocked admitted")
	}
	tier = profile.JSFirstParty
	if !n.ScriptAllowed(top, u("https://cdn.example.com/x"), netload.DestScript) || n.ScriptAllowed(frame, u("https://www.example.com/x"), netload.DestScript) || n.ScriptAllowed(top, u("https://other.org/x"), netload.DestScript) {
		t.Fatal("first party policy")
	}
	if _, err := n.Rules("https://unvisited.invalid/"); err == nil {
		t.Fatal("unvisited rules")
	}
	if _, err := n.Rules(top.URL.String()); err != nil {
		t.Fatal(err)
	}
}
func TestPrivacyBrokerPerTabCounts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	svc := contentblock.New(contentblock.Options{Rules: "/blocked.png$image"})
	defer svc.Close()
	loader := netload.NewLoader()
	loader.Blocker = svc
	a, b := NewNet(nil, loader), NewNet(nil, loader)
	nav := func(n *Net) Doc {
		u, _ := url.Parse(srv.URL)
		token := n.IssueNavToken(u)
		_, s, err := n.Do(context.Background(), NetRequest{URL: srv.URL, NavToken: token, Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
		if s != nil {
			s.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		d, _ := n.Docs.Top()
		return d
	}
	da := nav(a)
	nav(b)
	_, s, err := a.Do(context.Background(), NetRequest{Client: da.ID, URL: srv.URL + "/blocked.png", Dest: netload.DestImage, Mode: "no-cors", Credentials: "omit"})
	if s != nil {
		s.Close()
	}
	if err == nil {
		t.Fatal("image not blocked")
	}
	na, _, _, ia := a.ContentBlocking()
	nb, _, _, ib := b.ContentBlocking()
	if na != 1 || nb != 0 || ia == ib || ia == 0 || ib == 0 {
		t.Fatalf("counts %d/%d ids %d/%d", na, nb, ia, ib)
	}
}

// A page cannot fetch a script its tier refuses by claiming a frame.
func TestPrivacyBrokerFrameScriptRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/script" {
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte("globalThis.x=1"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>top</title>"))
	}))
	defer srv.Close()
	n := NewNet(nil, netload.NewLoader())
	n.SiteJSTier = func(*url.URL) profile.JSTier { return profile.JSBlocked }
	u, _ := url.Parse(srv.URL)
	_, s, err := n.Do(context.Background(), NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
	if s != nil {
		s.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	d, _ := n.Docs.Top()
	_, s, err = n.Do(context.Background(), NetRequest{Client: d.ID, FrameParent: d.ID, URL: srv.URL + "/script", Dest: netload.DestIframe, Mode: "navigate", Credentials: "omit"})
	if s != nil {
		s.Close()
	}
	if err == nil {
		t.Fatal("a frame navigation fetched a blocked script")
	}
}

// Rules for a document under an unrecorded local frame come from the
// tab's top document; a long chain of opaque records is refused.
func TestPrivacyBrokerLocalParentsAndDepth(t *testing.T) {
	d := NewDocs()
	n := NewNet(d, netload.NewLoader())
	n.SiteJSTier = func(*url.URL) profile.JSTier { return profile.JSAllowed }
	u := func(s string) *url.URL { v, _ := url.Parse(s); return v }
	svc := contentblock.New(contentblock.Options{Rules: "example.com##.ad"})
	pg := svc.NewPage(u("https://www.example.com/"), nil)
	id, _ := d.add(Doc{URL: u("https://www.example.com/"), Origin: "https://www.example.com", BlockPage: pg})
	r, err := n.RulesFor("about:srcdoc", "about:blank")
	if err != nil || r.Tier != profile.JSAllowed {
		t.Fatal("nested local frame lost its rules:", err)
	}
	parent := id
	last := ""
	for i := 0; i < 2*maxRulesDepth; i++ {
		last = "data:text/html," + strings.Repeat("x", i+1)
		parent, _ = d.add(Doc{URL: u(last), Parent: parent})
	}
	if _, err := n.RulesFor(last, ""); err == nil {
		t.Fatal("a chain past the depth bound was matched")
	}
}
