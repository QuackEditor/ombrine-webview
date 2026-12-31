package webapi

import (
	"strings"
	"testing"
)

func TestStorageIPCBounds(t *testing.T) {
	if ValidateStorageIPC([]byte(strings.Repeat("x", (1<<20)+1))) == nil {
		t.Fatal("huge value accepted")
	}
	raw, e := encodeSval(&sval{kind: svArray, length: 1 << 30})
	if e != nil {
		t.Fatal(e)
	}
	if ValidateStorageIPC(raw) == nil {
		t.Fatal("huge sparse array accepted")
	}
	vals := make([]*sval, 10001)
	for i := range vals {
		vals[i] = &sval{kind: svNull}
	}
	raw, e = encodeSval(&sval{kind: svSet, vals: vals})
	if e != nil {
		t.Fatal(e)
	}
	if ValidateStorageIPC(raw) == nil {
		t.Fatal("node flood accepted")
	}
	raw, e = encodeSval(&sval{kind: svString, s: "bounded"})
	if e != nil || ValidateStorageIPC(raw) != nil {
		t.Fatal("ordinary value refused", e)
	}
}
