package host

import (
	"browser/engine"
	"browser/netload"
	"browser/platform/sandbox"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestNonHardwareOverrideKeepsStrictCaps(t *testing.T) {
	t.Setenv("BROWSER_GPU", "")
	p := profile.OpenInMemory()
	defer p.Close()
	for _, mode := range []engine.HWVideoMode{engine.HWVideoOff, engine.HWVideoAll} {
		engine.SetHWVideoMode(p.Prefs(), mode)
		for _, value := range []string{"software", " SOFTWARE ", "off", "0", "none"} {
			t.Setenv("BROWSER_HWCODEC", value)
			if got := HardwareCaps(p, "https://evil.example/"); got&(sandbox.VideoDecode|sandbox.VideoEncode) != 0 {
				t.Fatalf("%s override grants media caps in %s mode: %v", value, mode, got)
			}
		}
	}
}

func TestNogpuHasNoNativeHardware(t *testing.T) {
	if sandbox.AvailableHardwareCaps(sandbox.GPU|sandbox.VideoDecode|sandbox.VideoEncode) != 0 {
		t.Skip("hardware available")
	}
	t.Setenv("BROWSER_GPU", "1")
	t.Setenv("BROWSER_HWCODEC", "hardware")
	if got := HardwareCaps(nil, "https://youtube.com/"); got != 0 {
		t.Fatalf("unavailable hardware caps: %v", got)
	}
}

func TestSoftwareOverrideDocumentMediaDenied(t *testing.T) {
	t.Setenv("BROWSER_HWCODEC", "software")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>document</p>"))
	}))
	defer srv.Close()
	n := broker.NewNet(nil, netload.NewLoader())
	u, _ := url.Parse(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, body, err := n.Do(ctx, broker.NetRequest{URL: srv.URL, NavToken: n.IssueNavToken(u), Dest: netload.DestDocument, Mode: "navigate", Credentials: "omit"})
	if body != nil {
		body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	// Even a preexisting widened process must deny this per-document request.
	tab := &Tab{net: n, caps: sandbox.VideoDecode | sandbox.VideoEncode}
	r := hardwareResponder{make(chan hardwareReply, 1)}
	tab.hardwarePolicy(wire.Msg{Kind: proto.KHardwarePolicy, Payload: proto.EncodeHardwarePolicy(resp.Client)}, r)
	select {
	case got := <-r.done:
		if got.err != "" {
			t.Fatal(got.err)
		}
		_, decode, encode, err := proto.DecodeHardwareDecision(got.b)
		if err != nil || decode || encode {
			t.Fatalf("software document: decode=%v encode=%v err=%v", decode, encode, err)
		}
	case <-ctx.Done():
		t.Fatal("hardware policy timed out")
	}
}
