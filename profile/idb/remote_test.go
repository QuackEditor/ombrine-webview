package idb

import (
	"browser/internal/storageipc"
	"encoding/json"
	"testing"
)

func remoteArgs(v ...any) []json.RawMessage {
	out := make([]json.RawMessage, len(v))
	for i, x := range v {
		out[i], _ = json.Marshal(x)
	}
	return out
}
func TestRemoteLimitsAndCrashAbort(t *testing.T) {
	f := NewFactory(Options{})
	defer f.Close()
	var events []RemoteEvent
	s := NewRemoteServer(f, nil, func(e RemoteEvent) { events = append(events, e) })
	defer s.Close()
	if _, e := s.Call("Open", 0, remoteArgs("db", uint64(1), false)...); e != nil {
		t.Fatal(e)
	}
	ev := events[0]
	if ev.Kind != "upgrade" {
		t.Fatal(ev)
	}
	if _, e := s.Call("CreateStore", ev.Tx, remoteArgs("s", KeyPath{}, false)...); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Call("Commit", ev.Tx, remoteArgs(false)...); e != nil {
		t.Fatal(e)
	}
	s.Call("Done", ev.Request)
	v, e := s.Call("Transaction", ev.Conn, remoteArgs([]string{"s"}, ReadWrite)...)
	if e != nil {
		t.Fatal(e)
	}
	tx := storageipc.Value[uint64](v, 0)
	if _, e = s.Call("Put", tx, remoteArgs(int64(1), []byte("x"), NumberKey(1), false)...); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 300; i++ {
		_, e = s.Call("Transaction", ev.Conn, remoteArgs([]string{"s"}, ReadOnly)...)
		if e != nil {
			break
		}
	}
	if e == nil {
		t.Fatal("transaction flood accepted")
	}
	s.Close()
	// Closing a crashed endpoint rolls back its open writer.
	var c *Conn
	f.Open("db", 1, nil, RequestCallbacks{Success: func(x *Conn, _ uint64) { c = x }}, ConnCallbacks{})
	if c == nil {
		t.Fatal("crash blocked next connection")
	}
	defer c.Close()
	bt, e := c.Transaction([]string{"s"}, ReadOnly, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer bt.Abort()
	_, ok, e := bt.Get(Source{Store: 1}, nil, false)
	if e != nil || ok {
		t.Fatal("uncommitted value survived", ok, e)
	}
}

func TestRemoteCursorFlood(t *testing.T) {
	f := NewFactory(Options{})
	defer f.Close()
	var events []RemoteEvent
	s := NewRemoteServer(f, nil, func(e RemoteEvent) { events = append(events, e) })
	defer s.Close()
	s.Call("Open", 0, remoteArgs("db", 1, false)...)
	ev := events[0]
	s.Call("CreateStore", ev.Tx, remoteArgs("s", KeyPath{}, false)...)
	s.Call("Put", ev.Tx, remoteArgs(int64(1), []byte("x"), NumberKey(1), false)...)
	s.Call("Commit", ev.Tx, remoteArgs(false)...)
	s.Call("Done", ev.Request)
	v, e := s.Call("Transaction", ev.Conn, remoteArgs([]string{"s"}, ReadOnly)...)
	if e != nil {
		t.Fatal(e)
	}
	tx := storageipc.Value[uint64](v, 0)
	var pos Record
	for i := 0; i < 300; i++ {
		v, e = s.Call("Iterate", tx, remoteArgs(Source{Store: 1}, Next, nil, nil, 1, nil, nil, false)...)
		if e != nil {
			break
		}
		if !storageipc.Value[bool](v, 1) {
			t.Fatal("record missing")
		}
		pos = storageipc.Value[Record](v, 0)
		if pos.RemoteCursor == 0 {
			t.Fatal("missing cursor handle")
		}
	}
	if e == nil {
		t.Fatal("cursor flood accepted")
	}
	// Cursor handles cannot be redeemed against a different transaction.
	v, e = s.Call("Transaction", ev.Conn, remoteArgs([]string{"s"}, ReadOnly)...)
	if e == nil {
		other := storageipc.Value[uint64](v, 0)
		if _, e = s.Call("Iterate", other, remoteArgs(Source{Store: 1}, Next, nil, &pos, 1, nil, nil, false)...); e == nil {
			t.Fatal("foreign cursor accepted")
		}
	}
	s.Call("Abort", tx)
	v, e = s.Call("Transaction", ev.Conn, remoteArgs([]string{"s"}, ReadOnly)...)
	if e != nil {
		t.Fatal("cursor charges not released", e)
	}
	tx = storageipc.Value[uint64](v, 0)
	v, e = s.Call("Iterate", tx, remoteArgs(Source{Store: 1}, Next, nil, nil, 1, nil, nil, false)...)
	if e != nil {
		t.Fatal(e)
	}
	pos = storageipc.Value[Record](v, 0)
	v, e = s.Call("Iterate", tx, remoteArgs(Source{Store: 1}, Next, nil, &pos, 1, nil, nil, false)...)
	if e != nil || storageipc.Value[bool](v, 1) {
		t.Fatal("cursor did not finish", e)
	}
}
