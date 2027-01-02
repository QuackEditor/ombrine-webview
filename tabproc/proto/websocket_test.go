package proto

import (
	"browser/netload"
	"bytes"
	"encoding/binary"
	"testing"
)

func TestWebSocketCodecs(t *testing.T) {
	q := WebSocketOpen{Client: 7, URL: "ws://localhost/", Protocols: []string{"echo"}}
	got, err := DecodeWebSocketOpen(q.Encode())
	if err != nil || got.Client != 7 || len(got.Protocols) != 1 {
		t.Fatal(got, err)
	}
	for _, b := range [][]byte{nil, q.Encode()[:5], append(q.Encode(), 0)} {
		if _, err := DecodeWebSocketOpen(b); err == nil {
			t.Fatal("accepted malformed open")
		}
	}
	id, info, err := DecodeWebSocketInfo(EncodeWebSocketInfo(5, netload.WebSocketInfo{URL: q.URL, Protocol: "echo"}))
	if err != nil || id != 5 || info.Protocol != "echo" {
		t.Fatal(id, info, err)
	}
	for _, v := range []netload.WebSocketMessage{{Type: 1, Payload: []byte("hello")}, {Type: 2, Payload: bytes.Repeat([]byte{9}, 3*WSChunkSize)}, {Type: 8, Clean: true, Code: 3001, Reason: "bye"}} {
		var b bytes.Buffer
		if err := WriteWebSocketMessage(&b, v); err != nil {
			t.Fatal(err)
		}
		got, err := ReadWebSocketMessage(&b)
		if err != nil || !bytes.Equal(v.Payload, got.Payload) || got.Code != v.Code || got.Reason != v.Reason {
			t.Fatal(got, err)
		}
	}
	for _, q := range []WebSocketChunk{{ID: 1, Type: 9, Final: true}, {ID: 1, Type: 8, Final: true, Code: 1006}, {ID: 1, Type: 8, Final: true, Code: 1000, Reason: string(bytes.Repeat([]byte{'a'}, 124))}, {ID: 1, Type: 2, Payload: make([]byte, WSChunkSize+1)}} {
		if _, err := DecodeWebSocketChunk(q.Encode()); err == nil {
			t.Fatal("accepted malformed chunk")
		}
	}
	var h [9]byte
	h[0] = 2
	binary.LittleEndian.PutUint32(h[4:], netload.WebSocketMaxMessage+1)
	if _, err := ReadWebSocketMessage(bytes.NewReader(h[:])); err == nil {
		t.Fatal("oversized record")
	}
	var b bytes.Buffer
	WriteWebSocketMessage(&b, netload.WebSocketMessage{Type: 2, Payload: make([]byte, 2*WSChunkSize)})
	if _, err := ReadWebSocketMessageBudget(&b, func(int64) bool { return false }); err == nil {
		t.Fatal("ignored budget")
	}
}
func FuzzWebSocketCodecs(f *testing.F) {
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		DecodeWebSocketOpen(b)
		DecodeWebSocketInfo(b)
		DecodeWebSocketChunk(b)
		ReadWebSocketMessage(bytes.NewReader(b))
	})
}
