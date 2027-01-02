package broker

import (
	"browser/netload"
	"net/url"
	"testing"
)

func TestDocumentAddressSpaceInheritance(t *testing.T) {
	for _, parentSpace := range []netload.AddressSpace{netload.AddressLoopback, netload.AddressPrivate, netload.AddressPublic} {
		docs := NewDocs()
		top, err := docs.add(Doc{URL: &url.URL{Scheme: "https", Host: "parent.test"}, AddressSpace: parentSpace})
		if err != nil {
			t.Fatal(err)
		}
		n := &Net{Docs: docs}
		for _, scheme := range []string{"http", "https", "ws", "wss", "about", "blob", "data", "file", "other", ""} {
			want := netload.AddressPublic
			switch scheme {
			case "about", "blob", "data":
				want = parentSpace
			case "file":
				want = netload.AddressLoopback
			}
			d := Doc{URL: &url.URL{Scheme: scheme}, Parent: top}
			if got := n.DocumentAddressSpace(d); got != want {
				t.Errorf("parent=%v scheme=%s got=%v want=%v", parentSpace, scheme, got, want)
			}
			d.AddressSpace = netload.AddressPrivate
			if got := n.DocumentAddressSpace(d); got != netload.AddressPrivate {
				t.Error("committed space ignored")
			}
		}
		network, err := docs.add(Doc{URL: &url.URL{Scheme: "https", Host: "proxied.test"}, Parent: top})
		if err != nil {
			t.Fatal(err)
		}
		if got := n.DocumentAddressSpace(Doc{URL: &url.URL{Scheme: "about", Opaque: "srcdoc"}, Parent: network}); got != netload.AddressPublic {
			t.Error("srcdoc crossed unknown network parent")
		}
		if got := n.DocumentAddressSpace(Doc{Parent: top}); got != netload.AddressPublic {
			t.Error("nil URL inherited")
		}
	}
}
