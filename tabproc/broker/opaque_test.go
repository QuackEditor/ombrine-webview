package broker

import (
	"testing"

	"browser/netload"
)

// OpaqueClient only lowers authority: a record of the tab loses its
// origin in place (its frames too for a sandbox), a new opaque record
// needs a known parent and never keeps a network URL the tab claims,
// and the documents limit holds.
func TestOpaqueClient(t *testing.T) {
	d := NewDocs()
	top, _ := d.add(Doc{URL: mustURL("http://127.0.0.1:8080/"), Origin: "http://127.0.0.1:8080"})
	frame, _ := d.add(Doc{URL: mustURL("https://ads.example/f"), Origin: "https://ads.example", Parent: top})
	inner, _ := d.add(Doc{URL: mustURL("https://cdn.example/x"), Origin: "https://cdn.example", Parent: frame})
	n := NewNet(d, netload.NewLoader())
	if _, err := n.OpaqueClient(0, ^DocID(0), false, ""); err == nil {
		t.Error("an unknown record made opaque")
	}
	if _, err := n.OpaqueClient(^DocID(0), 0, false, "data:text/html,x"); err == nil {
		t.Error("a record under an unknown parent")
	}
	if id, err := n.OpaqueClient(0, frame, true, "https://bank.example/"); err != nil || id != frame {
		t.Fatalf("in place: %v %v", id, err)
	}
	f, _ := d.Get(frame)
	in, _ := d.Get(inner)
	if f.Origin != "" || !f.Sandbox || f.URL.String() != "https://ads.example/f" || in.Origin != "" {
		t.Errorf("sandboxed: frame %+v, its frame %+v", f, in)
	}
	if tp, _ := d.Get(top); tp.Origin == "" {
		t.Error("the parent lost its origin")
	}
	for claimed, want := range map[string]string{
		"https://bank.example/": "about:blank", "file:///etc/passwd": "about:blank", "": "about:blank",
		"data:text/html,x": "data:text/html,x", "about:srcdoc": "about:srcdoc",
	} {
		id, err := n.OpaqueClient(top, 0, false, claimed)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := d.Get(id)
		if r.Origin != "" || r.Parent != top || r.URL.String() != want {
			t.Errorf("claimed %q: %+v", claimed, r)
		}
		// its requests: no origin, the space of the page that made it
		q, err := n.Build(NetRequest{Client: id, URL: "http://127.0.0.1:8080/i.png", Method: "GET", Dest: netload.DestImage, Mode: "no-cors", Credentials: "include"})
		if err != nil {
			t.Fatal(err)
		}
		if q.Initiator.String() != "about:blank" || !q.NoReferrer || q.Credentials != netload.CredentialsOmit || q.InitiatorAddressSpace != netload.AddressLoopback || !q.CrossSiteAncestor {
			t.Errorf("claimed %q: request %+v", claimed, q)
		}
		d.Remove(id)
	}
	for {
		if _, err := n.OpaqueClient(top, 0, false, ""); err != nil {
			break
		}
		if d.Len() > MaxDocs {
			t.Fatal("past the documents limit")
		}
	}
}
