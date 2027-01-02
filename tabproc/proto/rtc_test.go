package proto

import (
	"browser/rtc"
	"browser/rtc/ice"
	"encoding/json"
	"testing"
)

func TestRTCBounds(t *testing.T) {
	good := RTCRequest{Doc: 1, Handle: 2, Op: RTCSend, Data: []byte{1}}
	if _, err := DecodeRTCRequest(good.Encode()); err != nil {
		t.Fatal(err)
	}
	bad := []RTCRequest{{Doc: 1, Handle: 2, Op: RTCSend, Data: make([]byte, rtc.BufferSize+1)}, {Doc: 1, Op: RTCSend, Data: []byte{1}}, {Doc: 0, Op: RTCEnv}, {Doc: 1, Op: 255}, {Doc: 1, Handle: 1, Op: RTCPoll, Data: []byte{1}}, {Doc: 1, Op: RTCOpen, Data: make([]byte, 24<<10+1)}}
	for _, q := range bad {
		if _, err := DecodeRTCRequest(q.Encode()); err == nil {
			t.Fatalf("accepted %+v", q.Op)
		}
	}
	b := good.Encode()
	for i := range b {
		if _, err := DecodeRTCRequest(b[:i]); err == nil {
			t.Fatalf("truncated %d", i)
		}
	}
	b = append(b, 0)
	if _, err := DecodeRTCRequest(b); err == nil {
		t.Fatal("trailing byte")
	}
	for _, o := range []RTCOptions{{Servers: make([]ice.Server, 33)}, {Servers: []ice.Server{{URLs: make([]string, 33)}}}, {Ufrag: string(make([]byte, 257))}} {
		b, _ := json.Marshal(o)
		if _, err := DecodeRTCOptions(b); err == nil {
			t.Fatal("oversized options")
		}
	}
}
