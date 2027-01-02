package proto

import (
	"browser/profile"
	"bytes"
	"reflect"
	"testing"
)

func TestStorageCodec(t *testing.T) {
	q := StorageRequest{Client: 45, Token: 77, Op: StorageSet, Key: "\xed\xa0\x80", Data: bytes.Repeat([]byte("x"), 300000)}
	b := q.Encode()
	got, err := DecodeStorageRequest(b)
	if err != nil || !reflect.DeepEqual(q, got) {
		t.Fatal("request round trip", err)
	}
	for _, bad := range [][]byte{nil, b[:4], b[:len(b)-1], append(append([]byte(nil), b...), 0)} {
		if _, err := DecodeStorageRequest(bad); err == nil {
			t.Fatal("accepted malformed request")
		}
	}
	c := profile.StorageChange{Key: q.Key, OldValue: string(q.Data), NewValue: "b", OldNull: true, URL: "https://a.test/"}
	gotC, err := DecodeStorageChange(EncodeStorageChange(c))
	if err != nil || gotC != c {
		t.Fatal("change round trip", err)
	}
	ev := StorageEvent{Token: 44, Kind: ChannelSend, Data: q.Data}
	gotE, err := DecodeStorageEvent(ev.Encode())
	if err != nil || !reflect.DeepEqual(ev, gotE) {
		t.Fatal("event round trip", err)
	}
}

func TestSessionStorageCodecBounds(t *testing.T) {
	for op := byte(SessionLen); op <= SessionClear; op++ {
		q := StorageRequest{Client: 123, Op: op, Key: "key", Data: []byte("value")}
		got, err := DecodeStorageRequest(q.Encode())
		if err != nil || !reflect.DeepEqual(got, q) {
			t.Fatalf("op %d: %v", op, err)
		}
	}
	if _, err := DecodeStorageRequest(make([]byte, profile.MaxStorageBytes+1025)); err == nil {
		t.Fatal("oversized request accepted")
	}
	// An oversized field declaration must fail without allocating its claimed size.
	b := make([]byte, 17)
	b[16] = SessionSet
	b = append(b, 255, 255, 255, 255, 255, 255, 255, 255, 255, 1)
	if _, err := DecodeStorageRequest(b); err == nil {
		t.Fatal("huge field declaration accepted")
	}
}

func TestBucketEnvelopeBound(t *testing.T) {
	b := (StorageRequest{Client: 1, Op: BucketCall, Data: make([]byte, 3<<20)}).Encode()
	if _, e := DecodeStorageRequest(b); e == nil {
		t.Fatal("huge bucket envelope accepted")
	}
}
