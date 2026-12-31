package host

import (
	"browser/netload"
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
