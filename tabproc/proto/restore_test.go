package proto

import (
	"strings"
	"testing"
)

// TestRestoreEncodeLeavesOutLongURLs: an entry with a URL longer than the
// protocol carries is left out of a published history (the current index
// follows), rather than making the message undecodable.
func TestRestoreEncodeLeavesOutLongURLs(t *testing.T) {
	long := "https://example.test/" + strings.Repeat("a", int(maxURL))
	if len(long) <= int(maxURL) {
		t.Fatal("test URL not long enough")
	}
	r := Restore{Entries: []RestoreEntry{{URL: "https://a.test/", Title: "a"}, {URL: long, Title: "long"}, {URL: "https://c.test/", Title: "c"}}, Current: 2}
	got, err := DecodeRestore(r.Encode())
	if err != nil || len(got.Entries) != 2 || got.Current != 1 || got.Entries[1].URL != "https://c.test/" || got.Entries[0].URL != "https://a.test/" {
		t.Fatalf("long entry in the middle: %+v, %d entries, current %d, %v", got.Entries, len(got.Entries), got.Current, err)
	}
	r.Current = 0
	if got, err = DecodeRestore(r.Encode()); err != nil || len(got.Entries) != 2 || got.Current != 0 {
		t.Fatalf("current before a long entry: %d entries, current %d, %v", len(got.Entries), got.Current, err)
	}
	// the current entry itself cannot be published: nothing is
	r.Current = 1
	r.Entries = []RestoreEntry{{URL: "https://a.test/"}, {URL: long}}
	if r.Encode() != nil {
		t.Fatal("a history whose current URL cannot be carried was encoded")
	}
}
