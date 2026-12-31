package webapi

import (
	"bytes"
	"testing"
)

// The browser forwards another process's message as sent, without
// decoding or re-encoding it per receiver.
func TestCoordinationForwardsBytes(t *testing.T) {
	a := SharedCoordination("ns", "https://a.example", "https://a.example")
	b := SharedCoordination("ns", "https://a.example", "https://a.example")
	var got [][]byte
	sendA, cancelA, err := a.Channel("c", func([]byte) {})
	if err != nil {
		t.Fatal(err)
	}
	defer cancelA()
	_, cancelB, err := b.Channel("c", func(m []byte) { got = append(got, m) })
	if err != nil {
		t.Fatal(err)
	}
	defer cancelB()
	msg, err := encodeSval(&sval{kind: svArray, length: 3, vals: []*sval{{kind: svNumber, f: 1}, {kind: svNumber, f: 2}, {kind: svNumber, f: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sendA(msg); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0], msg) {
		t.Fatalf("got %d messages", len(got))
	}
	if sendA(make([]byte, (1<<20)+1)) == nil || len(got) != 1 {
		t.Fatal("oversized message forwarded")
	}
}
