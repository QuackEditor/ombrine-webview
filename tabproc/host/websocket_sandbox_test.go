//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTabWebSocket(t *testing.T) {
	skipUnavailable(t)
	frames := make(chan byte, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/socket" {
			fmt.Fprint(w, `<title>waiting</title><script>
var s=new WebSocket('ws://'+location.host+'/socket', 'echo');s.binaryType='arraybuffer';var n=0;
s.onopen=function(){s.send('hello');s.send(new Uint8Array([0,1,255]));};
s.onmessage=function(e){if(typeof e.data==='string'){if(e.data!=='hello'){document.title='bad text';return;}}else{var b=new Uint8Array(e.data);if(b.length!==3||b[2]!==255){document.title='bad binary';return;}}if(++n===2)s.close(3001,'done');};
s.onclose=function(e){document.title=e.wasClean&&e.code===3001&&s.protocol==='echo'?'echo passed':'bad close '+e.code;};s.onerror=function(){document.title='socket error';};
</script>`)
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: %s\r\nSec-WebSocket-Protocol: echo\r\n\r\n", netload.WebSocketAccept(r.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		for i := 0; i < 8; i++ {
			var h [2]byte
			if _, err := io.ReadFull(rw, h[:]); err != nil {
				return
			}
			if h[0]&0x80 == 0 || h[1]&0x80 == 0 {
				frames <- 0
				return
			}
			op := h[0] & 15
			n := int(h[1] & 127)
			if n >= 126 {
				frames <- 0
				return
			}
			var mask [4]byte
			if _, err := io.ReadFull(rw, mask[:]); err != nil {
				return
			}
			p := make([]byte, n)
			if _, err := io.ReadFull(rw, p); err != nil {
				return
			}
			for j := range p {
				p[j] ^= mask[j&3]
			}
			frames <- op
			rw.Write([]byte{0x80 | op, byte(n)})
			rw.Write(p)
			rw.Flush()
			if op == 8 {
				return
			}
		}
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.until(t, "text, binary and close echoes", func(s proto.State, _ *image.RGBA) bool { return s.Title == "echo passed" })
	for _, want := range []byte{1, 2, 8} {
		select {
		case got := <-frames:
			if got != want {
				t.Fatalf("frame %d want %d", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("missing frame")
		}
	}
}

// Exercise the host handler with a document ID retained by a compromised
// tab after navigation. No handshake may reach the endpoint.
func TestTabWebSocketRevoked(t *testing.T) {
	skipUnavailable(t)
	hits := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/socket" {
			hits <- struct{}{}
			http.Error(w, "unexpected", 400)
			return
		}
		fmt.Fprint(w, "<title>ready</title>")
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnState: w.onState, OnFrame: w.onFrame})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.until(t, "document", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	old, ok := tab.net.Docs.Top()
	if !ok {
		t.Fatal("no document")
	}
	if _, err = tab.net.CommitLocal(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err = tab.net.WebSocketRequest(old.ID, "ws"+strings.TrimPrefix(srv.URL, "http")+"/socket", nil); err == nil {
		t.Fatal("revoked document authorized")
	}
	watched, stop := tab.net.WatchDocument(ctx, broker.DocID(old.ID))
	defer stop()
	if watched.Err() == nil {
		t.Fatal("revoked document not canceled")
	}
	// Use the same responder handler used for child calls via a local mux pair.
	a, b := net.Pipe()
	server := wire.NewMux(wire.NewStreamConn(a), func(m wire.Msg, r wire.Responder) { tab.webSocket(m, r) }, wire.MuxOptions{})
	defer server.Close()
	client := wire.NewMux(wire.NewStreamConn(b), nil, wire.MuxOptions{})
	defer client.Close()
	_, body, err := client.CallStream(ctx, proto.KWebSocket, proto.WebSocketOpen{Client: uint64(old.ID), URL: "ws" + strings.TrimPrefix(srv.URL, "http") + "/socket"}.Encode())
	if err == nil {
		if body == nil {
			t.Fatal("missing stream")
		}
		defer body.Close()
		var one [1]byte
		if _, err = body.Read(one[:]); err == nil {
			t.Fatal("revoked WebSocket opened")
		}
	}
	select {
	case <-hits:
		t.Fatal("revoked document reached socket")
	default:
	}
}

func TestTabWebSocketRevocationClosesOpenSocket(t *testing.T) {
	skipUnavailable(t)
	ended := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/socket" {
			fmt.Fprint(w, `<title>waiting</title><script>var s=new WebSocket('ws://'+location.host+'/socket');s.onopen=function(){document.title='open';};</script>`)
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: %s\r\n\r\n", netload.WebSocketAccept(r.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		var one [1]byte
		_, err = rw.Read(one[:])
		if err != nil {
			ended <- struct{}{}
		}
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnState: w.onState, OnFrame: w.onFrame})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.until(t, "open socket", func(s proto.State, _ *image.RGBA) bool { return s.Title == "open" })
	if _, err = tab.net.CommitLocal(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked document retained socket")
	}
}
