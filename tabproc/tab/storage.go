package tab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webapi"
)

type remoteStorage struct {
	bucket *remoteBucket
	t      *tab
	client uint64
	mu     sync.Mutex
	// storage: the storage event deliveries of the windows sharing this
	// client (a page and its about:blank frames), by watch number
	storage   [2]map[uint64]func(webapi.StorageChange)
	callbacks map[uint64]func(proto.StorageEvent)
	seq       atomic.Uint64
}

func (t *tab) storageFor(client uint64) *remoteStorage {
	t.webStorageMu.Lock()
	defer t.webStorageMu.Unlock()
	if a := t.webStorage[client]; a != nil {
		return a
	}
	if client == 0 || len(t.webStorage) >= proto.MaxCoordination {
		return nil
	}
	var w wire.Writer
	w.U64(client)
	// The stream's call context must outlive the handshake.
	life, stop := context.WithCancel(context.Background())
	timer := time.AfterFunc(10*time.Second, stop)
	_, body, err := t.mux.CallStream(life, proto.KStorageWatch, w.Out())
	if err != nil || body == nil {
		timer.Stop()
		stop()
		return nil
	}
	var ready [1]byte
	_, err = io.ReadFull(body, ready[:])
	timer.Stop()
	if err != nil || ready[0] != 1 {
		body.Close()
		stop()
		return nil
	}
	a := &remoteStorage{t: t, client: client, callbacks: map[uint64]func(proto.StorageEvent){}}
	if t.webStorage == nil {
		t.webStorage = map[uint64]*remoteStorage{}
	}
	t.webStorage[client] = a
	go func() {
		defer stop()
		defer body.Close()
		defer func() { t.webStorageMu.Lock(); delete(t.webStorage, client); t.webStorageMu.Unlock() }()
		for {
			var head [4]byte
			if _, err := io.ReadFull(body, head[:]); err != nil {
				return
			}
			n := binary.LittleEndian.Uint32(head[:])
			if n > 33<<20 {
				return
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(body, b); err != nil {
				return
			}
			ev, err := proto.DecodeStorageEvent(b)
			if err != nil {
				return
			}
			a.mu.Lock()
			f := a.callbacks[ev.Token]
			var storage []func(webapi.StorageChange)
			idx := 0
			if ev.Kind == proto.SessionWatch {
				idx = 1
			}
			for _, d := range a.storage[idx] {
				storage = append(storage, d)
			}
			a.mu.Unlock()
			if ev.Kind == proto.StorageWatch || ev.Kind == proto.SessionWatch {
				c, err := proto.DecodeStorageChange(ev.Data)
				if err == nil {
					for _, d := range storage {
						d(webapi.StorageChange(c))
					}
				}
			} else if f != nil {
				f(ev)
			}
		}
	}()
	return a
}
func (a *remoteStorage) call(op byte, token uint64, key string, data []byte) ([]byte, error) {
	if a == nil {
		return nil, errors.New("storage denied")
	}
	// Reject before encoding or copying the caller's payload.
	if len(key) > profile.MaxStorageBytes || len(data) > profile.MaxStorageBytes || len(key)+len(data)+64 > profile.MaxStorageBytes+1024 {
		return nil, profile.ErrQuotaExceeded
	}
	b := (proto.StorageRequest{Client: a.client, Token: token, Op: op, Key: key, Data: data}).Encode()
	if len(b) > profile.MaxStorageBytes+1024 {
		return nil, profile.ErrQuotaExceeded
	}
	a.t.storageMu.Lock()
	defer a.t.storageMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for first := true; ; first = false {
		n := min(len(b), proto.StorageChunk)
		var w wire.Writer
		w.Bool(first)
		w.Bool(n == len(b))
		w.Bytes(b[:n])
		if n < len(b) {
			if _, err := a.t.mux.Call(ctx, proto.KWebStorage, w.Out()); err != nil {
				return nil, err
			}
			b = b[n:]
			continue
		}
		_, body, err := a.t.mux.CallStream(ctx, proto.KWebStorage, w.Out())
		if err != nil {
			return nil, err
		}
		defer body.Close()
		out, err := io.ReadAll(io.LimitReader(body, profile.MaxStorageBytes+2))
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || out[0] != 1 || len(out) > profile.MaxStorageBytes+1 {
			return nil, profile.ErrQuotaExceeded
		}
		return out[1:], nil
	}
}
func (a *remoteStorage) Len() int {
	b, _ := a.call(proto.StorageLen, 0, "", nil)
	n, _ := strconv.Atoi(string(b))
	return n
}
func (a *remoteStorage) Key(i int) (string, bool) {
	b, e := a.call(proto.StorageKey, 0, strconv.Itoa(i), nil)
	return string(b), e == nil
}
func (a *remoteStorage) Get(k string) (string, bool) {
	b, e := a.call(proto.StorageGet, 0, k, nil)
	return string(b), e == nil
}
func (a *remoteStorage) Set(k, v string) error {
	_, e := a.call(proto.StorageSet, 0, k, []byte(v))
	return e
}
func (a *remoteStorage) Remove(k string) { a.call(proto.StorageRemove, 0, k, nil) }
func (a *remoteStorage) Clear()          { a.call(proto.StorageClear, 0, "", nil) }

// WatchStorage subscribes one window. The browser sends a change to the
// client's other documents and tabs, not back to its own client: the
// windows sharing this client get each other's changes here.
func (a *remoteStorage) WatchStorage(session bool, deliver func(webapi.StorageChange)) (func(webapi.StorageChange), func(), bool) {
	idx := 0
	if session {
		idx = 1
	}
	n := a.seq.Add(1)
	a.mu.Lock()
	if a.storage[idx] == nil {
		a.storage[idx] = map[uint64]func(webapi.StorageChange){}
	}
	a.storage[idx][n] = deliver
	a.mu.Unlock()
	publish := func(c webapi.StorageChange) {
		a.mu.Lock()
		var others []func(webapi.StorageChange)
		for m, d := range a.storage[idx] {
			if m != n {
				others = append(others, d)
			}
		}
		a.mu.Unlock()
		for _, d := range others {
			d(c)
		}
	}
	return publish, func() { a.mu.Lock(); delete(a.storage[idx], n); a.mu.Unlock() }, true
}
func (a *remoteStorage) register(f func(proto.StorageEvent)) uint64 {
	n := a.seq.Add(1)
	a.mu.Lock()
	a.callbacks[n] = f
	a.mu.Unlock()
	return n
}
func (a *remoteStorage) cancel(op byte, n uint64) func() {
	var once sync.Once
	return func() { once.Do(func() { a.call(op, n, "", nil); a.mu.Lock(); delete(a.callbacks, n); a.mu.Unlock() }) }
}
func (a *remoteStorage) Channel(name string, deliver func([]byte)) (func([]byte) error, func(), error) {
	n := a.register(func(e proto.StorageEvent) { deliver(e.Data) })
	cancel := a.cancel(proto.ChannelClose, n)
	_, err := a.call(proto.ChannelOpen, n, name, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return func(b []byte) error { _, err := a.call(proto.ChannelSend, n, "", b); return err }, cancel, nil
}
func (a *remoteStorage) Lock(name, mode string, available, steal bool, deliver func(byte)) (func(), error) {
	n := a.register(func(e proto.StorageEvent) {
		if len(e.Data) == 1 {
			deliver(e.Data[0])
		}
	})
	cancel := a.cancel(proto.LockCancel, n)
	data := []byte{0, 0, 0}
	if mode == "shared" {
		data[0] = 1
	}
	if available {
		data[1] = 1
	}
	if steal {
		data[2] = 1
	}
	_, err := a.call(proto.LockRequest, n, name, data)
	if err != nil {
		cancel()
	}
	return cancel, err
}
func (a *remoteStorage) Query() (held, pending []webapi.LockInfo) {
	b, err := a.call(proto.LockQuery, 0, "", nil)
	var v [2][]webapi.LockInfo
	if err == nil {
		json.Unmarshal(b, &v)
	}
	return v[0], v[1]
}
func (t *tab) localStorage(client uint64) engine.StorageArea {
	if a := t.storageFor(client); a != nil {
		return a
	}
	return nil
}
func (t *tab) coordination(client uint64) webapi.Coordination {
	if a := t.storageFor(client); a != nil {
		return a
	}
	return nil
}

// Atomic mutations also let webapi delegate all quota accounting to the
// browser rather than enumerating the remote area before every write.
func (a *remoteStorage) Swap(k, v string) (string, bool, error) {
	b, err := a.call(proto.StorageSet, 0, k, []byte(v))
	if err != nil {
		return "", false, err
	}
	if len(b) == 0 {
		return "", false, profile.ErrQuotaExceeded
	}
	return string(b[1:]), b[0] == 1, nil
}
func (a *remoteStorage) Take(k string) (string, bool) {
	b, err := a.call(proto.StorageRemove, 0, k, nil)
	if err != nil || len(b) == 0 {
		return "", false
	}
	return string(b[1:]), b[0] == 1
}
func (a *remoteStorage) ClearAll() bool {
	b, err := a.call(proto.StorageClear, 0, "", nil)
	return err == nil && len(b) == 1 && b[0] == 1
}
