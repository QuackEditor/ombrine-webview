package webapi

import (
	"browser/internal/storageipc"
	"browser/profile/idb"
	"bytes"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
)

func amplificationValue(t *testing.T) []byte {
	t.Helper()
	buf := &sval{kind: svBuffer, bytes: bytes.Repeat([]byte{1}, 64<<10)}
	a := &sval{kind: svArray, length: 16}
	for i := 0; i < 16; i++ {
		a.keys = append(a.keys, fmt.Sprint(i))
		a.vals = append(a.vals, &sval{kind: svView, s: "Uint8Array", buf: buf, off: i, length: (64 << 10) - i})
	}
	v, e := encodeSval(&sval{kind: svObject, keys: []string{"a"}, vals: []*sval{a}})
	if e != nil {
		t.Fatal(e)
	}
	if e = ValidateStorageIPC(v); e != nil {
		t.Fatal(e)
	}
	return v
}

func TestIDBSharedExtractionBudget(t *testing.T) {
	value := amplificationValue(t)
	extract := (storageIPCCodec{}).NewKeyExtractor(nil)
	for i := 0; i < 64; i++ {
		keys, e := extract(value, idb.StringPath("a"), true)
		if e != nil {
			if i == 0 {
				t.Fatal(e)
			}
			return
		}
		if len(keys) != 16 {
			t.Fatal("partial keys", len(keys))
		}
	}
	t.Fatal("budget reset between indexes")
}

func TestIDBRemoteDerivedKeyBudget(t *testing.T) {
	f := idb.NewFactory(idb.Options{})
	defer f.Close()
	var events []idb.RemoteEvent
	s := idb.NewRemoteServer(f, StorageIPCCodec(), func(e idb.RemoteEvent) { events = append(events, e) })
	var budget atomic.Int64
	s.SetBudget(&budget)
	defer s.Close()
	args := func(v ...any) []json.RawMessage {
		a := make([]json.RawMessage, len(v))
		for i, x := range v {
			a[i], _ = json.Marshal(x)
		}
		return a
	}
	call := func(m string, id uint64, v ...any) []json.RawMessage {
		out, e := s.Call(m, id, args(v...)...)
		if e != nil {
			t.Fatal(m, e)
		}
		return out
	}
	call("Open", 0, "db", 1, false)
	ev := events[0]
	call("CreateStore", ev.Tx, "s", idb.KeyPath{}, false)
	for i := 0; i < 64; i++ {
		call("CreateIndex", ev.Tx, int64(1), fmt.Sprint(i), idb.StringPath("a"), false, true)
	}
	call("Commit", ev.Tx, false)
	out := call("Transaction", ev.Conn, []string{"s"}, idb.ReadWrite)
	tx := storageipc.Value[uint64](out, 0)
	value := amplificationValue(t)
	if _, e := s.Call("Put", tx, args(int64(1), value, idb.NumberKey(1), false)...); e == nil {
		t.Fatal("amplified keys accepted")
	} else if ie, ok := e.(*idb.Error); !ok || ie.Name != "QuotaExceededError" {
		t.Fatal("wrong refusal", e)
	}
	if n := budget.Load(); n > 32<<20 {
		t.Fatal("budget overshot", n)
	}
	// A failed request leaves no primary or index entries.
	out = call("Count", tx, idb.Source{Store: 1}, nil)
	if n := storageipc.Value[uint64](out, 0); n != 0 {
		t.Fatal("partial Put", n)
	}
	// Ordinary indexed writes still work after the refused request.
	small, e := encodeSval(&sval{kind: svObject, keys: []string{"a"}, vals: []*sval{{kind: svNumber, f: 2}}})
	if e != nil {
		t.Fatal(e)
	}
	call("Put", tx, int64(1), small, idb.NumberKey(1), false)
	call("Commit", tx, false)
	if n := budget.Load(); n != 0 {
		t.Fatal("budget leaked", n)
	}
}
