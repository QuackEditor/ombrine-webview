package host

import (
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// A request body larger than a message reaches the server whole.
func TestTabLargePost(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			ok := len(b) == 1<<20
			for i := range b {
				if b[i] != "abcdefgh"[i%8] {
					ok = false
					break
				}
			}
			fmt.Fprintf(w, "%d %v", len(b), ok)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<script>
fetch("/post", {method: "POST", body: "abcdefgh".repeat(131072)}).then(r => r.text()).then(t => document.title = "got " + t, e => document.title = "error " + e);
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the server's answer", func(s proto.State, _ *image.RGBA) bool { return s.Title == "got 1048576 true" })
}

type fakeResponder struct{ err string }

func (r *fakeResponder) Reply(wire.Kind, []byte) error { r.err = ""; return nil }
func (r *fakeResponder) Error(s string) error          { r.err = s; return nil }
func (r *fakeResponder) Stream() wire.StreamWriter     { return nil }
func (r *fakeResponder) Canceled() <-chan struct{}     { return nil }

// Bodies sent ahead stay within their limits.
func TestUploadLimits(t *testing.T) {
	tab := &Tab{}
	send := func(id uint64, n int, last bool) string {
		r := &fakeResponder{}
		tab.upload(wire.Msg{ID: 1, Payload: proto.Upload{ID: id, Data: make([]byte, n), Last: last}.Encode()}, r)
		return r.err
	}
	if e := send(1, 1000, false); e != "" {
		t.Fatal(e)
	}
	if _, ok := tab.takeUpload(1); ok {
		t.Fatal("incomplete body taken")
	}
	send(1, 10, true)
	if b, ok := tab.takeUpload(1); !ok || len(b) != 1010 {
		t.Fatal("body not taken", len(b), ok)
	}
	if _, ok := tab.takeUpload(1); ok {
		t.Fatal("taken twice")
	}
	// one body over the limit is dropped
	for range maxUploadBody/proto.MaxUploadPiece + 1 {
		if e := send(2, proto.MaxUploadPiece, false); e != "" {
			break
		}
	}
	if _, ok := tab.up.m[2]; ok || tab.up.bytes != 0 {
		t.Fatalf("oversized body kept (%d bytes)", tab.up.bytes)
	}
	// at most maxUploads unclaimed
	for i := range maxUploads {
		send(uint64(10+i), 1, false)
	}
	if e := send(99, 1, false); e == "" {
		t.Fatal("more unclaimed uploads than the limit")
	}
}
