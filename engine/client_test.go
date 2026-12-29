package engine

import (
	"context"
	"net/url"
	"testing"
	"time"

	"browser/netload"
)

type clientRemote struct{ seen []uint64 }

func (r *clientRemote) Fetch(ctx context.Context, q *netload.Request) (*netload.Response, error) {
	r.seen = append(r.seen, netload.ClientFrom(ctx))
	return &netload.Response{URL: q.URL}, nil
}
func (r *clientRemote) FetchStream(ctx context.Context, q *netload.Request) (*netload.Response, *netload.Stream, error) {
	v, e := r.Fetch(ctx, q)
	return v, nil, e
}
func TestDocumentClientContext(t *testing.T) {
	p := newWebPage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := &clientRemote{}
	l := &netload.Loader{Remote: r}
	if !p.Do(ctx, func(*Doc) {
		u, _ := url.Parse("https://192.0.2.1/")
		parent := p.newDoc(u)
		defer parent.destroy()
		parent.loadResponse(&netload.Response{URL: u, Client: 11, ContentType: "text/html", Body: []byte("<p>test</p>")})
		frame := p.newDocIn(u, parent, nil, sandboxFlags{}, parent, false)
		defer frame.destroy()
		frame.loadResponse(&netload.Response{URL: u, Client: 12, ContentType: "text/html", Body: []byte("<p>frame</p>")})
		blankURL, _ := url.Parse("about:blank")
		blank := p.newDocIn(blankURL, parent, nil, sandboxFlags{}, parent, false)
		defer blank.destroy()
		dataURL, _ := url.Parse("data:text/html,test")
		opaque := p.newDocIn(dataURL, parent, nil, sandboxFlags{}, parent, false)
		defer opaque.destroy()
		sandboxed := p.newDocIn(u, parent, nil, sandboxFlags{on: true}, parent, false)
		defer sandboxed.destroy()
		sandboxed.responseClient(&netload.Response{Client: 99})
		for _, ds := range []*docState{parent, frame, blank, opaque, sandboxed} {
			l.Fetch(ds.ctx, netload.Request{URL: u})
		}
	}) {
		t.Fatal("timeout")
	}
	want := []uint64{11, 12, 11, 0, 0}
	if len(r.seen) != len(want) {
		t.Fatal(r.seen)
	}
	for i, v := range want {
		if r.seen[i] != v {
			t.Fatal(r.seen)
		}
	}
}

// Only broker-issued frame IDs are withdrawn: a blank document may use
// its creator's client for requests but does not own that record.
func TestFrameGoneClient(t *testing.T) {
	var gone []uint64
	p := newWebPage(t, func(c *Config) { c.OnFrameGone = func(id uint64) { gone = append(gone, id) } })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !p.Do(ctx, func(*Doc) {
		u, _ := url.Parse("https://example.test/")
		parent := p.newDoc(u)
		parent.loadResponse(&netload.Response{URL: u, Client: 11, ContentType: "text/html"})
		frame := p.newDocIn(u, parent, nil, sandboxFlags{}, parent, false)
		frame.loadResponse(&netload.Response{URL: u, Client: 12, ContentType: "text/html"})
		blankURL, _ := url.Parse("about:blank")
		blank := p.newDocIn(blankURL, frame, nil, sandboxFlags{}, frame, false)
		blank.loadResponse(&netload.Response{URL: blankURL, ContentType: "text/html"})
		blank.destroy()
		if len(gone) != 0 {
			t.Error("blank revoked its creator")
		}
		opaque := p.newDocIn(u, frame, nil, sandboxFlags{on: true}, frame, false)
		opaque.loadResponse(&netload.Response{URL: u, Client: 13, ContentType: "text/html"})
		opaque.destroy()
		frame.destroy()
		frame.destroy()
		parent.destroy()
	}) {
		t.Fatal("timeout")
	}
	if len(gone) != 2 || gone[0] != 13 || gone[1] != 12 {
		t.Fatalf("revoked %v, want [13 12]", gone)
	}
}

// A data: frame's opaque record (Config.OpaqueClient) survives the
// second response pass and is revoked with the frame; its initial
// about:blank child uses it (the same opaque origin) without owning
// it; a failed request is not repeated.
func TestOpaqueFrameClient(t *testing.T) {
	var gone []uint64
	var asked []uint64 // parents
	fail := false
	p := newWebPage(t, func(c *Config) {
		c.OnFrameGone = func(id uint64) { gone = append(gone, id) }
		c.OpaqueClient = func(parent, id uint64, sandbox bool, u string) uint64 {
			asked = append(asked, parent)
			if fail {
				return 0
			}
			return 40 + uint64(len(asked))
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !p.Do(ctx, func(*Doc) {
		u, _ := url.Parse("https://example.test/")
		parent := p.newDoc(u)
		parent.loadResponse(&netload.Response{URL: u, Client: 11, ContentType: "text/html"})
		du, _ := url.Parse("data:text/html,x")
		frame := p.newDocIn(du, parent, nil, sandboxFlags{}, parent, false)
		resp := &netload.Response{URL: du, ContentType: "text/html"}
		frame.responseClient(resp) // commitFrame, then loadResponse: two passes
		frame.loadResponse(resp)
		if frame.client != 41 || frame.frameClient != 41 || len(asked) != 1 || asked[0] != 11 {
			t.Errorf("data: frame client %d frame %d, asked %v", frame.client, frame.frameClient, asked)
		}
		blankURL, _ := url.Parse("about:blank")
		blank := p.newDocIn(blankURL, frame, nil, sandboxFlags{}, frame, false)
		if blank.client != 41 || blank.frameClient != 0 {
			t.Errorf("blank child client %d frame %d", blank.client, blank.frameClient)
		}
		blank.destroy()
		frame.destroy()
		fail = true
		other := p.newDocIn(du, parent, nil, sandboxFlags{}, parent, false)
		other.responseClient(resp)
		other.loadResponse(resp)
		if len(asked) != 2 || other.client != 0 {
			t.Errorf("after a failure: asked %v, client %d", asked, other.client)
		}
		other.destroy()
		parent.destroy()
	}) {
		t.Fatal("timeout")
	}
	if len(gone) != 1 || gone[0] != 41 {
		t.Fatalf("revoked %v, want [41]", gone)
	}
}

// A data: frame that navigates itself to about:blank passes its record
// to the new document (same opaque origin, same client) instead of
// revoking it first; removing the frame then revokes it.
func TestSelfBlankKeepsRecord(t *testing.T) {
	live := map[uint64]bool{}
	next := uint64(100)
	tp := newWebPage(t, func(c *Config) {
		c.OpaqueClient = func(parent, id uint64, sandbox bool, u string) uint64 {
			if id != 0 {
				return id
			}
			next++
			live[next] = true
			return next
		}
		c.OnFrameGone = func(id uint64) { delete(live, id) }
	})
	srv := newServer(t, map[string]string{"/": `<iframe src="data:text/html,hello"></iframe>`})
	tp.load(srv.URL + "/")
	tp.waitFor("the data: frame", func(d *Doc) bool {
		c := childDoc(d)
		return c != nil && c.url.Scheme == "data" && c.client != 0
	})
	var owned uint64
	tp.do(func(d *Doc) {
		c := childDoc(d)
		owned = c.client
		c.navigate(navRequest{url: "about:blank", source: c})
	})
	tp.waitFor("the blank document", func(d *Doc) bool {
		c := childDoc(d)
		return c != nil && aboutName(c.url) == "blank"
	})
	tp.do(func(d *Doc) {
		c := childDoc(d)
		if c.client != owned || c.frameClient != owned || !live[owned] {
			t.Errorf("blank: client %d frame %d (owned %d, live %v)", c.client, c.frameClient, owned, live[owned])
		}
		for _, f := range d.Document().GetElementsByTagName("iframe") {
			f.Remove()
		}
	})
	tp.waitFor("the record revoked", func(d *Doc) bool { return !live[owned] })
}
