package broker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"browser/netload"
)

// A prompt ends with the document that asked: a new top-level document
// revokes it, and its dialog closes, whatever the tab does with the old
// fetch.
func TestAuthPromptEndsWithDocument(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			w.Header().Set("WWW-Authenticate", `Basic realm="old-page"`)
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("new page"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	docs := NewDocs()
	id, err := docs.add(Doc{URL: u, Origin: netload.Origin(u)})
	if err != nil {
		t.Fatal(err)
	}
	n := NewNet(docs, &netload.Loader{})
	entered := make(chan context.Context, 1)
	n.Auth = func(c context.Context, _ *netload.AuthPrompt) netload.AuthAnswer {
		entered <- c
		<-c.Done()
		return netload.AuthAnswer{Username: "u", Password: "p", OK: true}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() {
		defer close(done)
		_, s, _ := n.Do(ctx, NetRequest{Client: id, URL: srv.URL + "/auth", Mode: "no-cors", Credentials: "include"})
		if s != nil {
			s.Close()
		}
	}()
	var promptCtx context.Context
	select {
	case promptCtx = <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no auth prompt")
	}
	resp, s, err := n.Do(context.Background(), NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "include"})
	if s != nil {
		s.Close()
	}
	if err != nil || resp == nil {
		t.Fatalf("navigation: %v", err)
	}
	select {
	case <-promptCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the prompt outlived its revoked document")
	}
	// A revoked document's late challenge does not prompt at all.
	asked := false
	n.Auth = func(context.Context, *netload.AuthPrompt) netload.AuthAnswer {
		asked = true
		return netload.AuthAnswer{}
	}
	if _, s, _ := n.Do(context.Background(), NetRequest{Client: id, URL: srv.URL + "/auth", Mode: "no-cors", Credentials: "include"}); s != nil {
		s.Close()
	}
	if asked {
		t.Fatal("a revoked document prompted")
	}
}
