package host

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// TestFaviconIsBoundToTheCommittedDocument: an icon reaches the browser
// only for the document the broker committed, under that document's URL
// from the broker's record; one for a replaced document is dropped.
func TestFaviconIsBoundToTheCommittedDocument(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("page"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/first")
	n := broker.NewNet(broker.NewDocs(), netload.NewLoader())
	res, b, err := n.Do(context.Background(), broker.NetRequest{URL: srv.URL + "/first", Dest: netload.DestDocument, Mode: "navigate", Credentials: "include", NavToken: n.IssueNavToken(u)})
	if b != nil {
		b.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	var gotURL string
	var got image.Image
	tab := &Tab{net: n, o: Options{OnFavicon: func(u string, img image.Image) { gotURL, got = u, img }}}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))

	tab.faviconMessage(wire.Msg{Payload: proto.EncodeFavicon(uint64(res.Client)+1, img)})
	if got != nil {
		t.Fatal("an icon for another document reached the browser")
	}
	tab.faviconMessage(wire.Msg{Payload: proto.EncodeFavicon(uint64(res.Client), img)})
	if got == nil || gotURL != srv.URL+"/first" {
		t.Fatalf("icon %v for %q, want the committed document's", got != nil, gotURL)
	}
	tab.faviconMessage(wire.Msg{Payload: proto.EncodeFavicon(uint64(res.Client)+1, nil)})
	if got == nil {
		t.Fatal("a clear for another document cleared the icon")
	}
	tab.faviconMessage(wire.Msg{Payload: proto.EncodeFavicon(uint64(res.Client), nil)})
	if got != nil || gotURL != "" {
		t.Fatalf("clear: icon %v for %q", got, gotURL)
	}
}
