package broker

import (
	"browser/netload"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestHardwareCommitGateOpaqueRequirement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/opaque" {
			w.Header().Set("Content-Security-Policy", "sandbox")
		}
		w.Write([]byte("<p>document</p>"))
	}))
	defer srv.Close()
	for _, tc := range []struct {
		path           string
		source, opaque bool
	}{
		{"/live", false, false}, {"/opaque", false, true}, {"/source", true, true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			n := NewNet(nil, netload.NewLoader())
			u, _ := url.Parse(srv.URL + tc.path)
			called := 0
			n.AcceptNavigation = func(got *url.URL, _ *Doc, opaque bool) bool {
				called++
				want := u.String()
				if tc.source {
					want = "view-source:" + want
				}
				if got.String() != want || opaque != tc.opaque {
					t.Fatalf("gate got %s opaque=%v", got, opaque)
				}
				return true
			}
			token := n.IssueNavToken(u)
			if tc.source {
				token = n.IssueViewSourceToken(u)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, body, err := n.Do(ctx, NetRequest{URL: u.String(), NavToken: token, Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
			if body != nil {
				body.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			if called != 1 {
				t.Fatalf("gate calls: %d", called)
			}
			doc, ok := n.Docs.Top()
			if !ok || doc.Sandbox != tc.opaque || doc.ViewSource != tc.source {
				t.Fatalf("commit: %+v", doc)
			}
			if tc.source {
				// Engine reloads request the inner URL with the current document
				// as client; the browser must retain source-view authority.
				_, body, err := n.Do(ctx, NetRequest{Client: doc.ID, URL: u.String(), Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
				if body != nil {
					body.Close()
				}
				if err != nil {
					t.Fatal(err)
				}
				reloaded, ok := n.Docs.Top()
				if !ok || !reloaded.Sandbox || !reloaded.ViewSource || reloaded.ID == doc.ID || called != 2 {
					t.Fatalf("source reload: %+v calls=%d", reloaded, called)
				}
			}

		})
	}
}
