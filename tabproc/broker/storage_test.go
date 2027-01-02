package broker

import (
	"context"
	"testing"
	"time"
)

func TestStorageAuthority(t *testing.T) {
	d := NewDocs()
	a, _ := d.add(Doc{Origin: "https://a.example"})
	b, _ := d.add(Doc{Origin: "https://b.test", Parent: a})
	aa, _ := d.add(Doc{Origin: "https://a.example", Parent: b})
	opaque, _ := d.add(Doc{Parent: a, Sandbox: true})
	if key, ok := d.StorageKey(b); !ok || key.Origin != "https://b.test" || key.TopSite != "https://a.example" {
		t.Fatal(key, ok)
	}
	if _, ok := d.StorageKey(aa); ok {
		t.Fatal("persistent A-B-A")
	}
	if _, part, ok := d.CoordinationKey(aa); !ok || part != "https://a.example\x00cross-site-ancestor" {
		t.Fatal(part, ok)
	}
	for _, id := range []DocID{opaque, 99999} {
		if _, ok := d.StorageKey(id); ok {
			t.Fatal("unauthorized", id)
		}
	}
	if _, ok := NewDocs().StorageKey(a); ok {
		t.Fatal("foreign tab")
	}
	n := NewNet(d, nil)
	ctx, cancel := n.WatchDocument(context.Background(), b)
	defer cancel()
	d.makeOpaque(b, true)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("opaque did not revoke services")
	}
	d.Remove(a)
	if _, ok := d.StorageKey(a); ok {
		t.Fatal("revoked")
	}
}
