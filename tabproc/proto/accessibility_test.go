package proto

import (
	"browser/a11y"
	"strings"
	"testing"
)

func TestAXBounds(t *testing.T) {
	a := AX{Session: 1, Epoch: 1, Update: &a11y.Update{Reset: true, Nodes: []a11y.Node{{ID: 1, Name: "heading"}}}}
	if _, err := DecodeAX(a.Encode()); err != nil {
		t.Fatal(err)
	}
	a.Update.Nodes[0].Name = strings.Repeat("x", MaxAXString+1)
	if a.Encode() != nil {
		t.Fatal("oversized string")
	}
	if _, err := DecodeAX([]byte(`{"Session":1,"Update":{"Nodes":[{"Name":"` + strings.Repeat("x", MaxAXString+1) + `"}]}}`)); err == nil {
		t.Fatal("decode oversized string")
	}
	if _, err := DecodeAX([]byte(strings.Repeat(" ", MaxAXMessage+1))); err == nil {
		t.Fatal("oversized payload")
	}
	a.Update.Nodes = make([]a11y.Node, MaxAXNodes+1)
	if a.Encode() != nil {
		t.Fatal("too many nodes")
	}
	for _, b := range []string{`{"Session":1,"Extra":1}`, `{"Session":1} {}`, `{"Session":0}`} {
		if _, err := DecodeAX([]byte(b)); err == nil {
			t.Fatal(b)
		}
	}
}
