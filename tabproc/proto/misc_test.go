package proto

import (
	"browser/engine"
	"browser/tabproc/wire"
	"strings"
	"testing"
)

func TestMiscBounds(t *testing.T) {
	q := Misc{Op: "selection", Doc: 7, Text: strings.Repeat("a", MaxSelectedText)}
	b := EncodeMisc(q)
	got, e := DecodeMisc(b)
	if e != nil || got.Text != q.Text || len(b) > wire.MaxMsg-12 {
		t.Fatal("selection round trip", e)
	}
	q.Text += "x"
	if EncodeMisc(q) != nil {
		t.Fatal("oversize selection")
	}
	q = Misc{Batch: engine.TranslateBatch{Blocks: make([]engine.TranslateBlock, 201)}}
	if EncodeMisc(q) != nil {
		t.Fatal("too many blocks")
	}
	q = Misc{Translations: map[int]string{1: strings.Repeat("x", 64257)}}
	if EncodeMisc(q) != nil {
		t.Fatal("oversize translation")
	}
	for _, b := range [][]byte{nil, {1}, make([]byte, MaxMisc+1)} {
		if _, e := DecodeMisc(b); e == nil {
			t.Fatal("accepted invalid message")
		}
	}
}
func TestBlobBounds(t *testing.T) {
	q := Blob{Op: BlobAppend, Doc: 123, Data: make([]byte, BlobChunk)}
	b := q.Encode()
	got, e := DecodeBlob(b)
	if e != nil || len(got.Data) != BlobChunk || got.Doc != 123 {
		t.Fatal("roundtrip", e)
	}
	q.Data = make([]byte, BlobChunk+1)
	if q.Encode() != nil {
		t.Fatal("oversize chunk")
	}
	q = Blob{Op: BlobBegin, Size: BlobLimit + 1}
	if q.Encode() != nil {
		t.Fatal("oversize allocation")
	}
	for _, b := range [][]byte{nil, {1}, make([]byte, BlobChunk+18001)} {
		if _, e := DecodeBlob(b); e == nil {
			t.Fatal("accepted invalid blob")
		}
	}
}
