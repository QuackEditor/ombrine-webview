package host

import (
	"browser/netload"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestDownloadReaderCap(t *testing.T) {
	r := &downloadReader{io.NopCloser(strings.NewReader("abcd")), 3}
	for range 2 {
		if _, err := r.Read(make([]byte, 20)); !errors.Is(err, netload.ErrTooLarge) {
			t.Fatal(err)
		}
	}
	r = &downloadReader{io.NopCloser(strings.NewReader("abc")), 3}
	b, err := io.ReadAll(r)
	if err != nil || string(b) != "abc" {
		t.Fatal(string(b), err)
	}
}

// A tab cannot hand over bytes for an http(s) download: the browser
// fetches those itself, or a tab could save its own file as any site's.
func TestDownloadTransferOnlyLocal(t *testing.T) {
	got := 0
	tab := &Tab{o: Options{OnDownload: func(Download) { got++ }}}
	tab.download(wire.Msg{Payload: proto.EncodeDownload(proto.Download{URL: "https://trusted.example/update.bin", Transfer: 1})})
	if got != 0 {
		t.Fatal("an https download took the tab's bytes")
	}
}
