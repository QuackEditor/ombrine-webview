package host

import (
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"browser/netload"
	"browser/tabproc/broker"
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
	// a claimed body counts until its fetch ends
	if tab.up.bytes != 1010 {
		t.Fatalf("claimed body uncounted: %d", tab.up.bytes)
	}
	tab.releaseUpload(1010)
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

// Bodies of running fetches keep the budget: claiming one does not make
// room for the next.
func TestUploadBudgetSpansFetches(t *testing.T) {
	tab := &Tab{}
	full := func(id uint64) string {
		for i := 0; i < maxUploadBody/proto.MaxUploadPiece+1; i++ {
			n := min(proto.MaxUploadPiece, maxUploadBody-i*proto.MaxUploadPiece)
			r := &fakeResponder{}
			tab.upload(wire.Msg{ID: 1, Payload: proto.Upload{ID: id, Data: make([]byte, n), Last: n < proto.MaxUploadPiece || (i+1)*proto.MaxUploadPiece == maxUploadBody}.Encode()}, r)
			if r.err != "" {
				return r.err
			}
			if (i+1)*proto.MaxUploadPiece >= maxUploadBody {
				break
			}
		}
		return ""
	}
	for id := uint64(1); id <= 2; id++ {
		if e := full(id); e != "" {
			t.Fatal(id, e)
		}
		if _, ok := tab.takeUpload(id); !ok {
			t.Fatal("not taken", id)
		}
	}
	if e := full(3); e == "" {
		t.Fatal("a third 8 MiB body accepted while two fetches hold theirs")
	}
	tab.releaseUpload(maxUploadBody)
	if e := full(4); e != "" {
		t.Fatal("budget not returned:", e)
	}
}

// A chooser refused (no user input) answers at once, with no stream to
// wait on the tab's credit on the mux's one worker.
func TestFileChooserRefusedAtOnce(t *testing.T) {
	tab := &Tab{o: Options{OnChooseFiles: func(ChooseFilesRequest) []ChosenFile { t.Fatal("asked"); return nil }}}
	r := &fakeResponder{}
	tab.chooseFiles(wire.Msg{ID: 1, Payload: proto.ChooseFiles{}.Encode()}, r)
	if r.err != "denied" || tab.choosing.Load() {
		t.Fatalf("got %q, choosing %v", r.err, tab.choosing.Load())
	}
}

// A chunk for a socket whose document is gone is refused on the worker,
// before any send.
func TestWebSocketSendAfterRevocation(t *testing.T) {
	tab := &Tab{net: broker.NewNet(nil, nil)}
	tab.ws.open = map[uint64]*hostSocket{7: {doc: 42}}
	r := &fakeResponder{}
	tab.webSocketSend(wire.Msg{ID: 1, Payload: proto.WebSocketChunk{ID: 7, Type: 1, Final: true, Payload: []byte("x")}.Encode()}, r)
	if r.err != "WebSocket document gone" {
		t.Fatalf("got %q", r.err)
	}
}

// A storage change over a tab's event budget is refused before it is
// encoded: a large change published to many documents of one tab costs
// the browser one encoding, not one per document.
func TestStorageEventBudgetBeforeEncoding(t *testing.T) {
	var budget atomic.Int64
	ends := make([]*storageEndpoint, 3)
	for i := range ends {
		ends[i] = &storageEndpoint{budget: &budget, events: make(chan []byte, 64)}
	}
	big := 20 << 20
	if !ends[0].reserve(big) {
		t.Fatal("first event refused")
	}
	ends[0].push(make([]byte, big-10), big)
	if ends[1].reserve(big) || ends[2].reserve(big) {
		t.Fatal("events past the tab's budget accepted")
	}
	if got := budget.Load(); got != int64(big-10) {
		t.Fatalf("budget %d, want the queued event's size", got)
	}
}
