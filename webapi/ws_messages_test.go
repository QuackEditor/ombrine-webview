package webapi_test

import (
	"browser/netload"
	"browser/webapi"
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWebSocketMessageEndpointDeflate(t *testing.T) {
	srv := testDeflateServer(t, "permessage-deflate", func(_ *http.Request, r *bufio.Reader, w io.Writer) {
		pair := srvFlatePair{clientWinSize: 1 << 15}
		for i := 0; i < 5; i++ {
			f, err := readClientFrame(r)
			if err != nil {
				return
			}
			if f.op == 8 {
				writeServerFrame(w, true, false, 8, f.payload)
				return
			}
			if !f.rsv1 {
				return
			}
			plain, err := pair.inflate(f.payload)
			if err != nil {
				return
			}
			compressed, err := pair.deflate(plain)
			if err != nil {
				return
			}
			if writeServerFrame(w, true, true, f.op, compressed) != nil {
				return
			}
		}
	})
	target, _ := url.Parse("ws" + strings.TrimPrefix(srv.URL, "http"))
	initiator, _ := url.Parse(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var d webapi.WebSocketMessageDialer
	c, err := d.Dial(ctx, netload.NewLoader(), netload.WebSocketRequest{URL: target, Initiator: initiator})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Info().Extensions != "permessage-deflate" {
		t.Fatal(c.Info())
	}
	for _, typ := range []byte{1, 1, 2} {
		data := bytes.Repeat([]byte("message history "), 10000)
		if err := c.Send(netload.WebSocketMessage{Type: typ, Payload: data}); err != nil {
			t.Fatal(err)
		}
		got, err := c.Receive(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.Type != typ || !bytes.Equal(got.Payload, data) {
			t.Fatal("wrong echo")
		}
		got.Release()
	}
	if err = c.Send(netload.WebSocketMessage{Type: 8, Code: 3002, Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Receive(nil)
	if err != nil || got.Type != 8 || !got.Clean || got.Code != 3002 {
		t.Fatal(got, err)
	}
}
