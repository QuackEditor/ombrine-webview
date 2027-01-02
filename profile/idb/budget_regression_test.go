package idb

import (
	"browser/internal/storageipc"
	"fmt"
	"strings"
	"testing"
)

func TestRemoteSchemaMutationLimits(t *testing.T) {
	for _, method := range []string{"CreateStore", "CreateIndex", "RenameStore", "RenameIndex"} {
		t.Run(method, func(t *testing.T) {
			f := NewFactory(Options{})
			defer f.Close()
			var events []RemoteEvent
			s := NewRemoteServer(f, nil, func(e RemoteEvent) { events = append(events, e) })
			defer s.Close()
			call := func(m string, args ...any) error { _, e := s.Call(m, events[0].Tx, remoteArgs(args...)...); return e }
			if _, e := s.Call("Open", 0, remoteArgs("db", 1, false)...); e != nil {
				t.Fatal(e)
			}
			if e := call("CreateStore", "s", KeyPath{}, false); e != nil {
				t.Fatal(e)
			}
			if e := call("CreateIndex", int64(1), "i", StringPath("a"), false, false); e != nil {
				t.Fatal(e)
			}
			// Fill the exact remaining byte allowance with one store name.
			filler := strings.Repeat("x", remoteSchemaBytes-3)
			if e := call("CreateStore", filler, KeyPath{}, false); e != nil {
				t.Fatal(e)
			}
			var e error
			switch method {
			case "CreateStore":
				e = call(method, "z", KeyPath{}, false)
			case "CreateIndex":
				e = call(method, int64(1), "z", StringPath("a"), false, false)
			case "RenameStore":
				e = call(method, int64(1), "ss")
			case "RenameIndex":
				e = call(method, int64(1), int64(1), "ii")
			}
			if e == nil {
				t.Fatal("oversized schema accepted")
			}
			if e := call("Commit", false); e != nil {
				t.Fatal(e)
			}
			// Check persisted metadata rather than only the returned error.
			raw, ok, e := f.dbs["db"].store.Get(metaKey)
			if e != nil || !ok {
				t.Fatal(ok, e)
			}
			schema, ok := unmarshalSchema(raw)
			if !ok {
				t.Fatal("invalid schema")
			}
			n, size := schema.resourceUsage()
			if n != 3 || size != remoteSchemaBytes || schema.Store("s") == nil || schema.Store("s").Index("i") == nil {
				t.Fatal(n, size)
			}
		})
	}
}

func TestRemoteSchemaCombinedCountLimit(t *testing.T) {
	f := NewFactory(Options{})
	defer f.Close()
	var events []RemoteEvent
	s := NewRemoteServer(f, nil, func(e RemoteEvent) { events = append(events, e) })
	defer s.Close()
	s.Call("Open", 0, remoteArgs("db", 1, false)...)
	tx := events[0].Tx
	for i := 0; i < remoteSchemaCount/2; i++ {
		v, e := s.Call("CreateStore", tx, remoteArgs(fmt.Sprint(i), KeyPath{}, false)...)
		if e != nil {
			t.Fatal(i, e)
		}
		st := storageipc.Value[*StoreMeta](v, 0)
		if _, e = s.Call("CreateIndex", tx, remoteArgs(st.ID, "i", StringPath("a"), false, false)...); e != nil {
			t.Fatal(i, e)
		}
	}
	for _, m := range []string{"CreateStore", "CreateIndex"} {
		a := remoteArgs("extra", KeyPath{}, false)
		if m == "CreateIndex" {
			a = remoteArgs(int64(1), "extra", StringPath("a"), false, false)
		}
		if _, e := s.Call(m, tx, a...); e == nil {
			t.Fatal(m, "count overshoot")
		}
	}
	if _, e := s.Call("Schema", tx); e != nil {
		t.Fatal("schema at limit unreadable", e)
	}
	if _, e := s.Call("RenameIndex", tx, remoteArgs(int64(1), int64(1), "renamed")...); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Call("Commit", tx, remoteArgs(false)...); e != nil {
		t.Fatal(e)
	}
}

func TestRemoteSchemaRenameAcrossTransactions(t *testing.T) {
	for _, index := range []bool{false, true} {
		t.Run(fmt.Sprint("index=", index), func(t *testing.T) {
			f := NewFactory(Options{})
			defer f.Close()
			var events []RemoteEvent
			s := NewRemoteServer(f, nil, func(e RemoteEvent) { events = append(events, e) })
			defer s.Close()
			call := func(m string, id uint64, a ...any) {
				if _, e := s.Call(m, id, remoteArgs(a...)...); e != nil {
					t.Fatal(m, e)
				}
			}
			call("Open", 0, "db", 1, false)
			ev := events[len(events)-1]
			call("CreateStore", ev.Tx, "s", KeyPath{}, false)
			call("CreateIndex", ev.Tx, int64(1), "i", StringPath("a"), false, false)
			call("Commit", ev.Tx, false)
			call("Done", ev.Request)
			call("Close", ev.Conn)
			for version := 2; version <= 4; version++ {
				call("Open", 0, "db", version, false)
				ev = events[len(events)-1]
				method := "RenameStore"
				a := []any{int64(1), strings.Repeat("n", (version-1)*64<<10)}
				if index {
					method = "RenameIndex"
					a = []any{int64(1), int64(1), a[1]}
				}
				_, e := s.Call(method, ev.Tx, remoteArgs(a...)...)
				if (version == 2) != (e == nil) {
					t.Fatal(version, e)
				}
				call("Commit", ev.Tx, false)
				call("Done", ev.Request)
				call("Close", ev.Conn)
				_, size := f.dbs["db"].schema.resourceUsage()
				if size != 64<<10+2 {
					t.Fatal("schema grew after refused rename", size)
				}
			}
		})
	}
}

func TestKeyEncodedLen(t *testing.T) {
	for _, k := range []Key{NumberKey(1), DateKey(2), StrKey("a\x00😀"), BinaryKey([]byte{0, 1, 0}), ArrayKey([]Key{StrKey("\x00"), ArrayKey([]Key{NumberKey(3)})})} {
		if n := k.EncodedLen(); n != len(k.Encode()) {
			t.Fatal(n, len(k.Encode()))
		}
	}
}
