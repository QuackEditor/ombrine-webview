package host

import (
	"browser/internal/storageipc"
	"browser/profile/cachestore"
	"browser/profile/idb"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/webapi"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type documentBucket struct {
	mu     sync.Mutex
	dead   bool
	window time.Time
	calls  int
	idb    *idb.RemoteServer
	cache  *cachestore.Storage
	caches map[cachestore.CacheID]int
	bucket webapi.StorageBucket
}

func (b *documentBucket) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dead = true
	b.idb.Close()
	for id, n := range b.caches {
		for i := 0; i < n; i++ {
			b.cache.ReleaseCache(id)
		}
	}
}
func (t *Tab) bucketOperation(q proto.StorageRequest) ([]byte, error) {
	// This runs on the storage worker, never on the mux worker. The browser
	// selects the bucket and profile; the wire contains only a document ID.
	key, part, ok := t.net.Docs.CoordinationKey(broker.DocID(q.Client))
	if !ok || t.o.Profile == nil || t.o.Widget != "" || len(q.Data) > storageipc.MaxBytes {
		return nil, broker.ErrDenied
	}
	s := &t.webStorage
	s.mu.Lock()
	e := s.docs[q.Client]
	if e == nil {
		s.mu.Unlock()
		return nil, broker.ErrDenied
	}
	if e.failed == nil {
		e.failed = make(chan struct{})
	}
	b := e.bucket
	if b == nil {
		if s.bucketCount >= 8 {
			s.mu.Unlock()
			return nil, storageipc.ErrLimit
		}
		var bucket webapi.StorageBucket
		if part == key.TopSite {
			bucket = t.o.Profile.StorageBucket(key)
		} else {
			// Memory partitions are browser-tab scoped, as in the engine.
			id := key.Origin + "\x00" + part
			state := t.sessionState()
			state.mu.Lock()
			if state.buckets == nil {
				state.buckets = map[string]*browserMemoryBucket{}
			}
			mb := state.buckets[id]
			if mb == nil && len(state.buckets) < maxMemoryAreas {
				mb = newBrowserMemoryBucket(&state.bucketBytes)
				state.buckets[id] = mb
			}
			if mb != nil {
				bucket = mb
			}
			state.mu.Unlock()

		}
		if bucket == nil {
			s.mu.Unlock()
			return nil, broker.ErrDenied
		}
		cs, ok := bucket.(webapi.CacheStorageBucket)
		if !ok {
			s.mu.Unlock()
			return nil, broker.ErrDenied
		}
		b = &documentBucket{cache: cs.CacheStorage(), caches: map[cachestore.CacheID]int{}, bucket: bucket}
		b.idb = idb.NewRemoteServer(bucket.IndexedDB(), webapi.StorageIPCCodec(), func(ev idb.RemoteEvent) {
			data, err := storageipc.Encode(ev)
			if err == nil {
				ev := proto.StorageEvent{Kind: proto.BucketEvent, Token: q.Token, Data: data}
				n := len(data) + 32
				if e.reserve(n) {
					if !e.push(ev.Encode(), n) {
						e.failOnce.Do(func() { close(e.failed) })
					}
				} else {
					e.failOnce.Do(func() { close(e.failed) })
				}
			}
		})
		b.idb.SetBudget(&s.bucketStaged)
		s.bucketCount++
		e.bucket = b
	}
	s.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.dead {
		return nil, broker.ErrDenied
	}
	now := time.Now()
	if now.Sub(b.window) >= time.Second {
		b.window = now
		b.calls = 0
	}
	if b.calls >= 2048 {
		return nil, storageipc.ErrLimit
	}
	b.calls++
	var req storageipc.Request
	if err := storageipc.Decode(q.Data, &req); err != nil {
		return nil, err
	}
	if len(req.Args) > 16 {
		return nil, broker.ErrDenied
	}
	var vals []json.RawMessage
	var err error
	switch {
	case strings.HasPrefix(req.Method, "bucket."):
		switch req.Method {
		case "bucket.Estimate":
			u, q := b.bucket.Estimate()
			v, _ := json.Marshal([2]int64{u, q})
			vals = []json.RawMessage{v}
		case "bucket.Persisted":
			v, _ := json.Marshal(b.bucket.Persisted())
			vals = []json.RawMessage{v}
		case "bucket.Persist":
			v, _ := json.Marshal(b.bucket.Persist())
			vals = []json.RawMessage{v}
		default:
			return nil, broker.ErrDenied
		}
	case strings.HasPrefix(req.Method, "idb."):
		if req.Method == "idb.Put" {
			if len(req.Args) != 4 {
				return nil, broker.ErrDenied
			}
			value := storageipc.Value[[]byte](req.Args, 1)
			if err := webapi.ValidateStorageIPC(value); err != nil {
				return nil, err
			}
		}
		vals, err = b.idb.Call(strings.TrimPrefix(req.Method, "idb."), req.Handle, req.Args...)
	case strings.HasPrefix(req.Method, "cache."):
		method := strings.TrimPrefix(req.Method, "cache.")
		counts := map[string]int{"Open": 1, "Has": 1, "Names": 0, "Delete": 1, "Retain": 1, "ReleaseCache": 1, "Match": 5, "MatchAny": 4, "Put": 3, "DeleteEntries": 3, "Usage": 0}
		expected, known := counts[method]
		if !known || len(req.Args) != expected {
			return nil, broker.ErrDenied
		}
		switch method {
		case "Open", "Has", "Names", "Delete", "MatchAny", "Usage":
		case "Retain", "ReleaseCache", "Match", "DeleteEntries", "Put":
			if len(req.Args) < 1 {
				return nil, broker.ErrDenied
			}
			id := storageipc.Value[cachestore.CacheID](req.Args, 0)
			if _, ok := b.caches[id]; !ok {
				return nil, broker.ErrDenied
			}
		default:
			return nil, broker.ErrDenied
		}
		if method == "Open" && len(b.caches) >= 128 {
			return nil, storageipc.ErrLimit
		}
		if method == "Match" {
			method = "RemoteMatch"
		}
		if method == "MatchAny" {
			method = "RemoteMatchAny"
		}
		if method == "Retain" {
			id := storageipc.Value[cachestore.CacheID](req.Args, 0)
			if b.caches[id] >= 128 {
				return nil, storageipc.ErrLimit
			}
			b.caches[id]++
		}
		if method == "ReleaseCache" {
			id := storageipc.Value[cachestore.CacheID](req.Args, 0)
			if b.caches[id] <= 1 {
				return nil, nil
			}
			b.caches[id]--
		}
		vals, err = storageipc.Invoke(b.cache, method, req.Args)
		if method == "Open" && err == nil {
			id := storageipc.Value[cachestore.CacheID](vals, 0)
			if _, ok := b.caches[id]; !ok {
				b.caches[id] = 1
				b.cache.Retain(id)
			}
		}
	default:
		return nil, broker.ErrDenied
	}
	reply := storageipc.Reply{Values: vals}
	if err != nil {
		reply.Message = err.Error()
		reply.Name = "UnknownError"
		switch v := err.(type) {
		case *idb.Error:
			reply.Name = v.Name
			reply.Message = v.Message
		case *cachestore.Error:
			reply.Name = v.Name
			reply.Message = v.Msg
		}
	}
	return storageipc.Encode(reply)
}

// Browser memory partitions use the same quota coupling as ordinary buckets.
type browserMemoryBucket struct {
	used  atomic.Int64
	total *atomic.Int64
	f     *idb.Factory
	cs    *cachestore.Storage
}

func newBrowserMemoryBucket(total *atomic.Int64) *browserMemoryBucket {
	b := &browserMemoryBucket{total: total}
	b.f = idb.NewFactory(idb.Options{OnChange: b.changed, Quota: func() int64 { u, _ := b.cs.LoadedUsage(); return max((32<<20)-(b.total.Load()-b.used.Load())-u, 1) }})
	b.cs = cachestore.New(cachestore.Options{OnChange: b.changed, Quota: func() int64 { return max((32<<20)-(b.total.Load()-b.used.Load())-b.f.Usage(), 1) }})
	return b
}
func (b *browserMemoryBucket) IndexedDB() *idb.Factory           { return b.f }
func (b *browserMemoryBucket) CacheStorage() *cachestore.Storage { return b.cs }
func (b *browserMemoryBucket) Estimate() (int64, int64)          { return b.f.Usage() + b.cs.Usage(), 32 << 20 }
func (b *browserMemoryBucket) Persist() bool                     { return false }
func (b *browserMemoryBucket) Persisted() bool                   { return false }

func (b *browserMemoryBucket) changed() {
	u, _ := b.cs.LoadedUsage()
	u += b.f.Usage()
	old := b.used.Swap(u)
	b.total.Add(u - old)
}
