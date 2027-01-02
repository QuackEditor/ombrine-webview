package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func sessionTestTab(t *testing.T, p *profile.Profile, session *SessionStorage, addr string) (*Tab, uint64) {
	t.Helper()
	n := broker.NewNet(nil, p.NewLoader())
	u, _ := netload.ParseURL(addr)
	_, body, err := n.Do(context.Background(), broker.NetRequest{URL: u.String(), NavToken: n.IssueNavToken(u), Mode: "navigate", Credentials: "include", Dest: netload.DestDocument})
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		body.Close()
	}
	d, _ := n.Docs.Top()
	tab := &Tab{net: n, o: Options{Profile: p, SessionStorage: session}}
	local, coord, ok := tab.storageAuthority(uint64(d.ID))
	if !ok {
		t.Fatal("local authority")
	}
	area, ok := tab.sessionAuthority(uint64(d.ID))
	if !ok {
		t.Fatal("session authority")
	}
	e := &storageEndpoint{budget: &tab.webStorage.queued, events: make(chan []byte, 64), coord: coord}
	e.sub = local.Subscribe(func(profile.StorageChange) {})
	e.sessionSub = area.Subscribe(func(profile.StorageChange) {})
	t.Cleanup(e.sub.Cancel)
	t.Cleanup(e.sessionSub.Cancel)
	tab.webStorage.docs = map[uint64]*storageEndpoint{uint64(d.ID): e}
	return tab, uint64(d.ID)
}

func TestSessionStorageProcessReplacement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	session := new(SessionStorage)
	a, id := sessionTestTab(t, p, session, srv.URL)
	call := func(tab *Tab, client uint64, op byte, value string) ([]byte, error) {
		return tab.storageOperation(proto.StorageRequest{Client: client, Op: op, Key: "key", Data: []byte(value)})
	}
	if _, err := call(a, id, proto.SessionSet, "saved"); err != nil {
		t.Fatal(err)
	}
	if p.LocalStorage(srv.URL).Len() != 0 {
		t.Fatal("session write reached localStorage")
	}
	b, next := sessionTestTab(t, p, session, srv.URL)
	if v, err := call(b, next, proto.SessionGet, ""); err != nil || string(v) != "saved" {
		t.Fatalf("replacement read %q: %v", v, err)
	}
	c, other := sessionTestTab(t, p, new(SessionStorage), srv.URL)
	if _, err := call(c, other, proto.SessionGet, ""); err == nil {
		t.Fatal("independent tab read session")
	}
	if _, err := call(b, id, proto.SessionSet, "foreign"); err == nil {
		t.Fatal("foreign document accepted")
	}
	a.net.Docs.Remove(broker.DocID(id))
	if _, err := call(a, id, proto.SessionSet, "revoked"); err == nil {
		t.Fatal("revoked document accepted")
	}
	if v, _ := call(b, next, proto.SessionGet, ""); string(v) != "saved" {
		t.Fatal("refused write changed area")
	}
	if _, err := call(b, next, proto.SessionSet, strings.Repeat("x", profile.MaxStorageBytes)); err == nil {
		t.Fatal("quota bypass")
	}
}

func TestSessionStorageAreaBounds(t *testing.T) {
	var s SessionStorage
	for i := 0; i < maxSessionAreas; i++ {
		if s.area(strconv.Itoa(i)) == nil {
			t.Fatal("area refused", i)
		}
	}
	for i := maxSessionAreas; i < maxSessionAreas+1000; i++ {
		if s.area(strconv.Itoa(i)) != nil {
			t.Fatal("area cap exceeded")
		}
	}
	if s.area("0") == nil || len(s.areas) != maxSessionAreas {
		t.Fatal("existing area lost")
	}
}

func TestSessionStorageTotalBoundsAndRelease(t *testing.T) {
	p := profile.OpenInMemory()
	defer p.Close()
	session := new(SessionStorage)
	var tabs []*Tab
	var clients []uint64
	value := []byte(strings.Repeat("x", 4<<20))
	for i := 0; i < 8; i++ {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
		defer srv.Close()
		tab, id := sessionTestTab(t, p, session, srv.URL)
		tabs = append(tabs, tab)
		clients = append(clients, id)
		_, err := tab.storageOperation(proto.StorageRequest{Client: id, Op: proto.SessionSet, Key: "key", Data: value})
		if i < 7 && err != nil {
			t.Fatal(err)
		}
		if i == 7 && err == nil {
			t.Fatal("per-tab byte budget exceeded across origins")
		}
	}
	if _, err := tabs[0].storageOperation(proto.StorageRequest{Client: clients[0], Op: proto.SessionClear}); err != nil {
		t.Fatal(err)
	}
	if _, err := tabs[7].storageOperation(proto.StorageRequest{Client: clients[7], Op: proto.SessionSet, Key: "key", Data: value}); err != nil {
		t.Fatal("clear did not return byte budget", err)
	}
	if session.bytes != 7*(len(value)+3) || session.entries != 7 {
		t.Fatal("incorrect accounting", session.bytes, session.entries)
	}
	if _, err := tabs[7].storageOperation(proto.StorageRequest{Client: clients[7], Op: proto.SessionRemove, Key: "key"}); err != nil {
		t.Fatal(err)
	}
	if session.bytes != 6*(len(value)+3) || session.entries != 6 {
		t.Fatal("remove did not return budget")
	}
}

func TestSessionStorageEntryFlood(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	state := new(SessionStorage)
	tab, id := sessionTestTab(t, p, state, srv.URL)
	put := func(key string) error {
		_, err := tab.storageOperation(proto.StorageRequest{Client: id, Op: proto.SessionSet, Key: key})
		return err
	}
	for i := 0; i < maxSessionEntries; i++ {
		if err := put(strconv.Itoa(i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := put("overflow"); err == nil {
		t.Fatal("entry flood exceeded budget")
	}
	if err := put("0"); err != nil {
		t.Fatal("overwrite at cap refused", err)
	}
	if _, err := tab.storageOperation(proto.StorageRequest{Client: id, Op: proto.SessionRemove, Key: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := put("replacement"); err != nil {
		t.Fatal("remove did not return entry budget", err)
	}
	if state.entries != maxSessionEntries {
		t.Fatal("entry accounting", state.entries)
	}
}

type sessionFloodResponder struct{ rejected bool }

func (r *sessionFloodResponder) Reply(wire.Kind, []byte) error { return nil }
func (r *sessionFloodResponder) Error(string) error            { r.rejected = true; return nil }
func (r *sessionFloodResponder) Stream() wire.StreamWriter     { return nil }
func (r *sessionFloodResponder) Canceled() <-chan struct{}     { return nil }

func TestSessionStorageRequestFlood(t *testing.T) {
	tab := new(Tab)
	// Keep this admission window stable even on an overloaded test host.
	tab.webStorage.window = time.Now().Add(time.Hour)
	var w wire.Writer
	w.Bool(true)
	w.Bool(false)
	w.Bytes([]byte{1})
	m := wire.Msg{ID: 1, Payload: w.Out()}
	for i := 0; i < 8192; i++ {
		var r sessionFloodResponder
		tab.webStorageCall(m, &r)
		if r.rejected {
			t.Fatal("premature rejection", i)
		}
	}
	for i := 0; i < 1000; i++ {
		var r sessionFloodResponder
		tab.webStorageCall(m, &r)
		if !r.rejected || len(tab.webStorage.buf) != 0 {
			t.Fatal("flood retained or admitted request")
		}
	}
}
