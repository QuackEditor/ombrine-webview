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
