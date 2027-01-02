package host

import (
	"browser/engine"
	"browser/netload"
	"browser/profile/vault"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// A login the server rejected offers no password to save (Sol review).
func TestRejectedSubmissionOffersNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.WriteHeader(403)
		}
		w.Write([]byte("rejected"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	n := broker.NewNet(broker.NewDocs(), netload.NewLoader())
	res, b, err := n.Do(context.Background(), broker.NetRequest{URL: srv.URL, Dest: netload.DestDocument, Mode: "navigate", Credentials: "include", NavToken: n.IssueNavToken(u)})
	if b != nil {
		b.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	d, ok := n.Docs.Get(broker.DocID(res.Client))
	if !ok {
		t.Fatal("no document")
	}
	v := vault.OpenMemory(vault.Options{})
	defer v.Close()
	offered := false
	tab := &Tab{o: Options{Credentials: engine.Config{Vault: v, OnPasswordOffer: func(o engine.PasswordOffer) { offered = true; t.Logf("offer: %+v", o) }}}}
	tab.credentials.offer = &proto.Credentials{Doc: uint64(d.ID), Offer: engine.PasswordOffer{Origin: d.Origin, Username: "alice", Password: "incorrect"}}
	tab.credentials.candidateAt = time.Now()
	q := broker.NetRequest{Client: d.ID, URL: srv.URL, Method: "POST", Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Dest: netload.DestDocument, Mode: "navigate", Credentials: "include", Body: []byte("unrelated=data")}
	res, b, err = n.Do(context.Background(), q)
	if b != nil {
		b.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 403 {
		t.Fatalf("status %d", res.Status)
	}
	tab.credentialSubmission(q, d, true, res)
	if offered {
		t.Fatal("a rejected POST offered to save its password")
	}
}

// A login submitted with method=get (a top-level GET document navigation
// the broker carried) offers to save the password, as a POST does.
func TestGetFormSubmissionOffers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("welcome"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	n := broker.NewNet(broker.NewDocs(), netload.NewLoader())
	res, b, err := n.Do(context.Background(), broker.NetRequest{URL: srv.URL, Dest: netload.DestDocument, Mode: "navigate", Credentials: "include", NavToken: n.IssueNavToken(u)})
	if b != nil {
		b.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	d, ok := n.Docs.Get(broker.DocID(res.Client))
	if !ok {
		t.Fatal("no document")
	}
	v := vault.OpenMemory(vault.Options{})
	defer v.Close()
	var got engine.PasswordOffer
	tab := &Tab{o: Options{Credentials: engine.Config{Vault: v, OnPasswordOffer: func(o engine.PasswordOffer) { got = o }}}}
	tab.credentials.offer = &proto.Credentials{Doc: uint64(d.ID), Offer: engine.PasswordOffer{Username: "alice", Password: "s3cret"}}
	tab.credentials.candidateAt = time.Now()
	u2, _ := url.Parse(srv.URL + "/login?user=alice&pw=s3cret")
	q := broker.NetRequest{Client: d.ID, URL: u2.String(), Method: "GET", Dest: netload.DestDocument, Mode: "navigate", Credentials: "include"}
	res, b, err = n.Do(context.Background(), q)
	if b != nil {
		b.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	tab.credentialSubmission(q, d, true, res)
	if got.Password != "" || tab.credentials.offer == nil {
		t.Fatal("ordinary GET consumed a pending login")
	}
	q.FormSubmit = true
	tab.credentialSubmission(q, d, true, res)
	if got.Password != "s3cret" || got.Username != "alice" {
		t.Fatalf("no save offer for a GET login: %+v", got)
	}
	if got.Origin != d.Origin {
		t.Fatalf("origin %q not from the browser's record %q", got.Origin, d.Origin)
	}
}
