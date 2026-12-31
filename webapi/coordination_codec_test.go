package webapi

import (
	"bytes"
	"testing"
)

func TestBroadcastIPCDecodeBounds(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("garbage"), bytes.Repeat([]byte{0}, (1<<20)+1)} {
		if _, _, err := decodeBroadcast(b); err == nil {
			t.Fatal("malformed clone accepted")
		}
	}
	for _, v := range []*sval{{kind: svArray, length: 1 << 28}, {kind: svBuffer, length: 1 << 28}} {
		b, err := encodeSval(v)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := decodeBroadcast(b); err == nil {
			t.Fatal("oversized metadata accepted")
		}
	}
	v := &sval{kind: svObject, keys: []string{"self"}}
	v.vals = []*sval{v}
	b, err := encodeSval(v)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := decodeBroadcast(b)
	if err != nil || got.vals[0] != got {
		t.Fatal("cycle lost", err)
	}
}
