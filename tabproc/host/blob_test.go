package host

import (
	"browser/netload"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

func TestBlobIdentityAndLifetime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	makeTab := func(p *profile.Profile) *Tab {
		n := broker.NewNet(nil, p.NewLoader())
		u, _ := netload.ParseURL(srv.URL)
		_, s, e := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
		if e != nil {
			t.Fatal(e)
		}
		if s != nil {
			s.Close()
		}
		return &Tab{net: n, o: Options{Profile: p}}
	}
	a, b := makeTab(p), makeTab(p)
	d, _ := a.net.Docs.Top()
	key, ok := a.blobKey(uint64(d.ID))
	if !ok {
		t.Fatal("own denied")
	}
	if _, ok := b.blobKey(uint64(d.ID)); ok {
		t.Fatal("foreign doc authorized")
	}
	life, err := a.net.BlobDocument(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.net.BlobDocument(d.ID); err == nil {
		t.Fatal("foreign blob lifetime granted")
	}
	if _, ok := a.net.Docs.Find(func(v broker.Doc) bool { return v.ID == life }); ok {
		t.Fatal("auxiliary lifetime exposed as a page")
	}
	u := "blob:" + key.origin + "/test"
	e := &browserBlob{owner: a, doc: uint64(life), key: key, data: make([]byte, 32)}
	runtime.AddCleanup(&e.data[0], releaseBlobAllocation, blobAllocation{a, len(e.data)})
	a.blobs.entries = map[string]*browserBlob{u: e}
	a.blobs.bytes = len(e.data)
	browserBlobs.Lock()
	browserBlobs.entries[u] = e
	browserBlobs.bytes += len(e.data)
	browserBlobs.count++
	browserBlobs.Unlock()
	defer a.sweepBlobs(true)
	if _, ok := b.blobLookup(u, &key); !ok {
		t.Fatal("same origin denied")
	}
	for _, k := range []blobIdentity{{key.ns, "https://other.invalid", key.part}, {key.ns, key.origin, "other"}, {"another profile", key.origin, key.part}} {
		if _, ok := b.blobLookup(u, &k); ok {
			t.Fatal("foreign identity accepted")
		}
	}
	a.net.RevokeFrame(life)
	if _, ok := a.net.Docs.Get(d.ID); !ok {
		t.Fatal("revoked inherited network authority with blob document")
	}
	if _, ok := b.blobLookup(u, &key); ok {
		t.Fatal("removed creator still accessible")
	}
	a.sweepBlobs(false)
	if len(a.blobs.entries) != 0 {
		t.Fatal("removed creator retains URL")
	}
	// A response still holding bytes must keep them charged after revocation.
	if a.blobs.bytes == 0 {
		t.Fatal("live backing bytes escaped accounting")
	}
	e.data = nil
	runtime.GC()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.blobs.mu.Lock()
		n := a.blobs.bytes
		a.blobs.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("dead backing allocation was not released")
}

// A refused request must not allocate a pending blob or queue background work.
func TestBlobRefusesBeforeAllocation(t *testing.T) {
	tab := &Tab{net: broker.NewNet(nil, netload.NewLoader())}
	for _, q := range []proto.Blob{{Op: proto.BlobBegin, Doc: 123, Size: proto.BlobLimit}, {Op: proto.BlobBegin, Doc: 0, Size: proto.BlobLimit}} {
		r := &blobTestResponder{done: make(chan string, 1)}
		tab.blobMessage(wire.Msg{ID: 1, Payload: q.Encode()}, r)
		select {
		case msg := <-r.done:
			if msg == "" {
				t.Fatal("accepted foreign document")
			}
		case <-time.After(time.Second):
			t.Fatal("refusal blocked")
		}
		if tab.blobs.pending != nil || tab.blobs.bytes != 0 {
			t.Fatal("allocated before authorization")
		}
	}
	tab.blobs.busy.Store(true)
	r := &blobTestResponder{done: make(chan string, 1)}
	tab.blobMessage(wire.Msg{ID: 1, Payload: proto.Blob{Op: proto.BlobBegin}.Encode()}, r)
	if <-r.done == "" {
		t.Fatal("admitted concurrent request")
	}
}

type blobTestResponder struct{ done chan string }

func (r *blobTestResponder) Reply(wire.Kind, []byte) error { r.done <- ""; return nil }
func (r *blobTestResponder) Error(s string) error          { r.done <- s; return nil }
func (r *blobTestResponder) Stream() wire.StreamWriter     { return nil }
func (r *blobTestResponder) Canceled() <-chan struct{}     { return nil }
