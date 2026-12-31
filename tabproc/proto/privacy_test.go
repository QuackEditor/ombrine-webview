package proto

import (
	"strings"
	"testing"
)

func TestPrivacyDecodeBounds(t *testing.T) {
	for _, b := range [][]byte{[]byte(`{"URL":`), []byte(`{} {}`), []byte(strings.Repeat(" ", MaxPrivacyBytes+1))} {
		var q PrivacyQuery
		if DecodePrivacy(b, &q) == nil {
			t.Fatal("malformed policy accepted")
		}
	}
}
