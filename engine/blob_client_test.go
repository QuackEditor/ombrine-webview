package engine

import (
	"context"
	"net/url"
	"testing"
	"time"

	"browser/netload"
	"browser/webapi"
)

func TestBlobOwnerUsesFinalClient(t *testing.T) {
	var parents []uint64
	next := uint64(40)
	p := newWebPage(t, func(c *Config) {
		c.LocalDocumentClient = func() uint64 { return 10 }
		c.OpaqueClient = func(parent, id uint64, _ bool, _ string) uint64 {
			if id != 0 {
				return id
			}
			next++
			return next
		}
		c.BlobDocument = func(parent uint64) uint64 {
			parents = append(parents, parent)
			if parent == 0 {
				t.Error("blob owner bound before document client")
			}
			return parent + 1000
		}
		c.BlobURLs = func(uint64) webapi.BlobURLs { return nil }
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !p.Do(ctx, func(*Doc) {
		parents = nil // Exclude the page's initial about:blank window.
		local, _ := url.Parse("data:text/html,top")
		top := p.newDoc(local)
		defer top.destroy()
		data, _ := url.Parse("data:text/html,frame")
		child := p.newDocIn(data, top, nil, sandboxFlags{}, top, false)
		defer child.destroy()
		child.responseClient(&netload.Response{})
		httpURL, _ := url.Parse("https://example.test/")
		p.clientNext = 20
		httpTop := p.newDoc(httpURL)
		defer httpTop.destroy()
		frame := p.newDocIn(data, httpTop, nil, sandboxFlags{}, httpTop, false)
		defer frame.destroy()
		p.clientNext = 21
		sandbox := p.newDocIn(httpURL, httpTop, nil, sandboxFlags{on: true}, httpTop, false)
		defer sandbox.destroy()
		for _, ds := range []*docState{top, child, httpTop, frame, sandbox} {
			if ds.blobOwner != ds.client+1000 {
				t.Errorf("owner %d, client %d", ds.blobOwner, ds.client)
			}
		}
	}) {
		t.Fatal("timeout")
	}
	want := []uint64{10, 41, 20, 42, 21}
	if len(parents) != len(want) {
		t.Fatalf("blob parents %v, want %v", parents, want)
	}
	for i, v := range want {
		if parents[i] != v {
			t.Fatalf("blob parents %v, want %v", parents, want)
		}
	}
}
