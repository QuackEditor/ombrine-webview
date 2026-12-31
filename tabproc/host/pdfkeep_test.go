package host

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
)

// A PDF too large to keep for saving still reaches the tab whole.
func TestKeepPDFTooLargeStillStreams(t *testing.T) {
	n := maxSavedPDF + 3<<20
	src := bytes.Repeat([]byte("p"), n)
	resp := &netload.Response{Body: src[:512]}
	body := netload.NewRemoteStream(io.NopCloser(bytes.NewReader(src[512:])), 1<<30, nil)
	tab := &Tab{}
	got, s, err := tab.keepPDF(resp, body)
	if err != nil {
		t.Fatal(err)
	}
	if proto.EncodeHead(got, s == nil) == nil {
		t.Fatal("the response head does not fit")
	}
	total := len(got.Body)
	if s != nil {
		for {
			b, e := s.Next()
			total += len(b)
			if e != nil {
				if !errors.Is(e, io.EOF) {
					t.Fatal(e)
				}
				break
			}
		}
	}
	if total != n {
		t.Fatalf("got %d bytes, want %d", total, n)
	}
	if tab.features.pdf != nil {
		t.Fatal("an oversized PDF was kept")
	}
}
