package broker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"browser/netload"
)

// A frame the process policy refuses (a site without the GPU or media
// permission of a widened process) is never delivered there.
func TestFramePolicyGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>page</p>"))
	}))
	defer srv.Close()
	n := NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL)
	_, s, err := n.Do(context.Background(), NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
	if s != nil {
		s.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	top, _ := n.Docs.Top()
	frame := func() error {
		_, s, err := n.Do(context.Background(), NetRequest{Client: top.ID, FrameParent: top.ID, URL: srv.URL + "/frame", Dest: netload.DestIframe, Mode: "navigate", Credentials: "omit"})
		if s != nil {
			s.Close()
		}
		return err
	}
	allow := false
	asked := 0
	n.AcceptFrame = func(*url.URL) bool { asked++; return allow }
	if frame() == nil || asked != 1 {
		t.Fatal("a refused frame was delivered")
	}
	allow = true
	if err := frame(); err != nil {
		t.Fatal(err)
	}
}
