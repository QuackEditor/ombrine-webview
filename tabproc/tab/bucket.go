package tab

import (
	"browser/internal/storageipc"
	"browser/profile/cachestore"
	"browser/profile/idb"
	"browser/tabproc/proto"
	"browser/webapi"
	"encoding/json"
)

type remoteBucket struct {
	info storageipc.Call
	f    *idb.Factory
	cs   *cachestore.Storage
}

func (b *remoteBucket) IndexedDB() *idb.Factory           { return b.f }
func (b *remoteBucket) CacheStorage() *cachestore.Storage { return b.cs }
func (b *remoteBucket) Estimate() (int64, int64) {
	v, e := b.info("Estimate", 0)
	if e != nil {
		return 0, 0
	}
	r := storageipc.Value[[2]int64](v, 0)
	return r[0], r[1]
}
func (b *remoteBucket) Persist() bool {
	v, _ := b.info("Persist", 0)
	return storageipc.Value[bool](v, 0)
}
func (b *remoteBucket) Persisted() bool {
	v, _ := b.info("Persisted", 0)
	return storageipc.Value[bool](v, 0)
}
func (t *tab) storageBucket(client uint64) webapi.StorageBucket {
	a := t.storageFor(client)
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bucket != nil {
		return a.bucket
	}
	token := a.seq.Add(1)
	call := func(prefix string) storageipc.Call {
		return func(method string, id uint64, args ...any) ([]json.RawMessage, error) {
			req := storageipc.Request{Method: prefix + method, Handle: id}
			for _, arg := range args {
				v, e := storageipc.Encode(arg)
				if e != nil {
					return nil, e
				}
				req.Args = append(req.Args, v)
			}
			// RawMessage byte slices are already JSON; bound the final envelope too.
			data, e := json.Marshal(req)
			if e != nil || len(data) > storageipc.MaxBytes {
				return nil, storageipc.ErrLimit
			}
			data, e = a.call(proto.BucketCall, token, "", data)
			if e != nil {
				return nil, e
			}
			var reply storageipc.Reply
			if e = storageipc.Decode(data, &reply); e != nil {
				return nil, e
			}
			if reply.Name != "" {
				if prefix == "idb." {
					return nil, &idb.Error{Name: reply.Name, Message: reply.Message}
				}
				return nil, &cachestore.Error{Name: reply.Name, Msg: reply.Message}
			}
			return reply.Values, nil
		}
	}
	f, c := idb.NewRemote(call("idb."))
	a.callbacks[token] = func(ev proto.StorageEvent) {
		var e idb.RemoteEvent
		if storageipc.Decode(ev.Data, &e) == nil {
			c.Deliver(e)
		}
	}
	a.bucket = &remoteBucket{info: call("bucket."), f: f, cs: cachestore.NewRemote(call("cache."))}
	return a.bucket
}
