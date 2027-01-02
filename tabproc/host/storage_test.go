package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"browser/netload"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

func TestWebStorageRefusesForeignAndRevoked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	commit := func() *broker.Net {
		n := broker.NewNet(nil, p.NewLoader())
		u, _ := netload.ParseURL(srv.URL)
		_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			body.Close()
		}
		return n
	}
	n, foreign := commit(), commit()
	d, _ := n.Docs.Top()
	f, _ := foreign.Docs.Top()
	tab := &Tab{net: n, o: Options{Profile: p}}
	for _, id := range []uint64{uint64(f.ID), 0, 1 << 63} {
		if _, _, ok := tab.storageAuthority(id); ok {
			t.Fatal("foreign authority", id)
		}
		for _, op := range []byte{proto.StorageGet, proto.StorageSet, proto.ChannelOpen, proto.LockRequest} {
			if _, err := tab.storageOperation(proto.StorageRequest{Client: id, Op: op, Key: "secret", Data: []byte("stolen")}); err == nil {
				t.Fatal("foreign operation", op)
			}
		}
	}
	if _, _, ok := tab.storageAuthority(uint64(d.ID)); !ok {
		t.Fatal("own denied")
	}
	area, coord, _ := tab.storageAuthority(uint64(d.ID))
	e := &storageEndpoint{budget: &tab.webStorage.queued, events: make(chan []byte, 2), channels: map[uint64]func([]byte) error{}, cancels: map[uint64]func(){}, coord: coord}
	e.sub = area.Subscribe(func(profile.StorageChange) {})
	defer e.sub.Cancel()
	tab.webStorage.docs = map[uint64]*storageEndpoint{uint64(d.ID): e}
	if _, err := tab.storageOperation(proto.StorageRequest{Client: uint64(d.ID), Op: proto.StorageSet, Key: "quota", Data: []byte(strings.Repeat("x", 6<<20))}); err == nil {
		t.Fatal("browser quota bypassed")
	}
	for i := 0; i < proto.MaxCoordination; i++ {
		if _, err := tab.storageOperation(proto.StorageRequest{Client: uint64(d.ID), Token: uint64(i + 1), Op: proto.ChannelOpen, Key: "channel"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tab.storageOperation(proto.StorageRequest{Client: uint64(d.ID), Token: 9999, Op: proto.LockRequest, Key: "overflow", Data: []byte{0, 0, 0}}); err == nil {
		t.Fatal("tab resource limit bypassed")
	}
	for _, cancel := range e.cancels {
		defer cancel()
	}
	n.Docs.Remove(d.ID)
	if _, _, ok := tab.storageAuthority(uint64(d.ID)); ok {
		t.Fatal("revoked authority")
	}
	if _, err := tab.storageOperation(proto.StorageRequest{Client: uint64(d.ID), Op: proto.StorageSet, Key: "x", Data: []byte("y")}); err == nil {
		t.Fatal("revoked write")
	}
	if p.LocalStorage(srv.URL).Len() != 0 {
		t.Fatal("denied writes changed profile")
	}
}
func TestStorageEventQueueBounds(t *testing.T) {
	var budget atomic.Int64
	e := &storageEndpoint{events: make(chan []byte, 2), budget: &budget}
	for i := 0; i < 1000; i++ {
		e.enqueue(proto.StorageEvent{Kind: proto.ChannelSend, Data: make([]byte, 1024)})
	}
	if len(e.events) != 2 || budget.Load() > 2100 {
		t.Fatal("queue not bounded", len(e.events), budget.Load())
	}
	budget.Store(32 << 20)
	e.enqueue(proto.StorageEvent{Data: []byte("full")})
	if len(e.events) != 2 || budget.Load() != 32<<20 {
		t.Fatal("budget exceeded")
	}
}
