package tab

import (
	"strings"
	"testing"
	"unicode/utf8"

	"browser/a11y"
	"browser/tabproc/proto"
)

func TestClipAXUnicodePublication(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"empty", "", ""},
		{"short", "日本語 café 😀", "日本語 café 😀"},
		{"ascii", strings.Repeat("a", axString+1), strings.Repeat("a", axString)},
		{"two byte boundary", strings.Repeat("é", 5000), strings.Repeat("é", axString/2)},
		{"three byte split", strings.Repeat("中", 3000), strings.Repeat("中", axString/3)},
		{"four byte boundary", strings.Repeat("😀", 2200), strings.Repeat("😀", axString/4)},
		{"two byte split", strings.Repeat("a", axString-1) + "é", strings.Repeat("a", axString-1)},
		{"four byte split", strings.Repeat("a", axString-2) + "😀", strings.Repeat("a", axString-2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := &a11y.Update{Title: tc.input, Nodes: []a11y.Node{{Name: tc.input}}}
			clipped := clipAXUpdate(original)
			if got := clipped.Nodes[0].Name; got != tc.want || !utf8.ValidString(got) {
				t.Fatalf("clipped name: %d bytes, valid UTF-8=%v, want %d bytes", len(got), utf8.ValidString(got), len(tc.want))
			}
			b := (proto.AX{Session: 1, Epoch: 1, Update: clipped}).Encode()
			if b == nil {
				t.Fatal("clipped publication cannot be encoded")
			}
			decoded, err := proto.DecodeAX(b)
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Update.Title != tc.want || decoded.Update.Nodes[0].Name != tc.want {
				t.Fatal("publication changed during transport")
			}
			if original.Title != tc.input || original.Nodes[0].Name != tc.input {
				t.Fatal("clipping modified the original publication")
			}
		})
	}
}
