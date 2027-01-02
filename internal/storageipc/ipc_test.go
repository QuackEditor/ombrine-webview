package storageipc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBounds(t *testing.T) {
	for _, s := range []string{strings.Repeat("[", 65) + strings.Repeat("]", 65), strings.Repeat("x", MaxBytes+1)} {
		var v any
		if Decode([]byte(s), &v) == nil {
			t.Fatal("accepted oversized envelope")
		}
	}
	if _, e := Encode(make([]byte, MaxBytes)); e == nil {
		t.Fatal("encoded huge bytes")
	}
	if _, e := Encode(make([]byte, 200000)); e != nil {
		t.Fatal(e)
	}
}

type checked struct{}

func (checked) ValidRemote() bool { return true }

type receiver struct{}

func (receiver) Nil(v *checked) bool { return v == nil }
func TestNilValidation(t *testing.T) {
	v, e := Invoke(receiver{}, "Nil", []json.RawMessage{json.RawMessage("null")})
	if e != nil || !Value[bool](v, 0) {
		t.Fatal(v, e)
	}
}
