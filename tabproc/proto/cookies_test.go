package proto_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

// A tab never gets a response's cookies: here an image of another site
// that sets an HttpOnly session cookie, through the broker and the
// head encoding the host uses.
func TestResponseCookiesStayInBrowser(t *testing.T) {
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>attacker</html>"))
	}))
	defer attacker.Close()
	victim := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Set-Cookie", "session=secret; Path=/; HttpOnly; SameSite=None")
		w.Header().Add("set-cookie2", "old=1")
		w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer victim.Close()
	n := broker.NewNet(nil, &netload.Loader{})
	u, _ := url.Parse(attacker.URL)
	resp, s, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "include"})
	if s != nil {
		s.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	image, body, err := n.Do(context.Background(), broker.NetRequest{Client: broker.DocID(resp.Client), URL: victim.URL + "/pixel", Dest: netload.DestImage, Mode: "no-cors", Credentials: "include"})
	if body != nil {
		defer body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := proto.DecodeHead(proto.EncodeHead(image, body == nil))
	if err != nil {
		t.Fatal(err)
	}
	for k := range got.Header {
		if proto.SecretResponseHeader(k) {
			t.Fatalf("the tab got %s: %q", k, got.Header[k])
		}
	}
	if got.Header.Get("Content-Type") != "image/png" {
		t.Fatal("the other headers should stay")
	}
}
