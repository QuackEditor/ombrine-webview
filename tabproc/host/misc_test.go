package host

import (
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiscReplyRefusals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	for _, mode := range []string{"bounded", "wrong epoch", "removed", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			n := broker.NewNet(nil, netload.NewLoader())
			u, _ := netload.ParseURL(srv.URL)
			_, body, e := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
			if e != nil {
				t.Fatal(e)
			}
			if body != nil {
				body.Close()
			}
			a, b := net.Pipe()
			server := wire.NewMux(wire.NewStreamConn(a), func(m wire.Msg, r wire.Responder) {
				q, _ := proto.DecodeMisc(m.Payload)
				v := proto.Misc{Doc: q.Doc, Text: "abcdefghijk"}
				switch mode {
				case "wrong epoch":
					v.Doc++
				case "removed":
					n.Docs.Remove(broker.DocID(q.Doc))
				case "oversize":
					r.Reply(proto.KMisc, []byte{255, 255, 255})
					return
				}
				r.Reply(proto.KMisc, proto.EncodeMisc(v))
			}, wire.MuxOptions{Workers: 1})
			defer server.Close()
			client := wire.NewMux(wire.NewStreamConn(b), func(wire.Msg, wire.Responder) {}, wire.MuxOptions{Workers: 1})
			defer client.Close()
			tab := &Tab{net: n, mux: client}
			v := tab.MiscCall(proto.Misc{Op: "selection", N: 7})
			if mode == "bounded" {
				if v.Text != "abcdefg" {
					t.Fatalf("selection %q", v.Text)
				}
			} else if v.Text != "" {
				t.Fatal("accepted stale/oversize text")
			}
		})
	}
}
