package idb

import (
	"encoding/binary"

	"browser/profile/idb/kv"
)

// ReplicaLimit bounds the initial in-memory copy in an isolated app.
// Subsequent commits send only changed records. A stale copy must reload
// before writing again, never overwrite a newer commit or a data clear.
const ReplicaLimit = 16 << 20

type Replica struct {
	f          *Factory
	generation uint64
}

// Snapshot returns a consistent initial image and a write lease retained
// by the browser. The process cannot supply a generation or a file name.
func (f *Factory) Snapshot() ([]byte, *Replica) {
	f.lock()
	defer f.unlock()
	f.scan()
	if f.closed || f.usageLocked() > ReplicaLimit {
		return nil, nil
	}
	var b []byte
	for _, d := range f.dbs {
		if d.store == nil {
			continue
		}
		if len(d.txs) > 0 {
			return nil, nil
		}
		data, err := d.store.SnapshotBatch(ReplicaLimit - len(b) - 4)
		if err != nil {
			return nil, nil
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
		b = append(b, data...)
	}
	return b, &Replica{f, f.generation}
}

// NewReplica creates a page-local IndexedDB backend. The browser has to
// acknowledge each write before a transaction can report success.
func NewReplica(b []byte, write func(name string, batch []byte) bool) *Factory {
	if len(b) > ReplicaLimit || write == nil {
		return nil
	}
	f := NewFactory(Options{Quota: func() int64 { return ReplicaLimit }})
	f.mirror = write
	for len(b) > 0 {
		if len(b) < 4 {
			return nil
		}
		n := int(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if n <= 0 || n > len(b) {
			return nil
		}
		st := kv.OpenMemory(kv.Options{})
		tx := st.Begin()
		defer tx.Rollback()
		if !tx.ApplyBatch(b[:n], ReplicaLimit) || tx.Commit(false) != nil {
			return nil
		}
		sc := storedSchema(st)
		if sc == nil || f.dbs[sc.Name] != nil {
			return nil
		}
		d := f.db(sc.Name)
		d.store, d.schema = st, sc
		b = b[n:]
	}
	return f
}

func storedSchema(st *kv.Store) *Schema {
	raw, ok, err := st.Get(metaKey)
	if !ok || err != nil {
		return nil
	}
	sc, ok := unmarshalSchema(raw)
	if !ok || sc.Version == 0 {
		return nil
	}
	return sc
}

// Apply commits one database transaction. A nil batch deletes the database.
func (r *Replica) Apply(name string, batch []byte) bool {
	f := r.f
	f.lock()
	defer f.unlock()
	if f.closed || f.generation != r.generation || len(name) > kv.MaxKeySize || f.broken[fileName(name)] {
		return false
	}
	d := f.dbs[name]
	if d == nil {
		if len(f.dbs) >= f.opts.MaxDatabases || batch == nil {
			return false
		}
		d = f.db(name)
	}
	if len(d.conns) > 0 || len(d.queue) > 0 || len(d.txs) > 0 {
		return false
	}
	if batch == nil {
		d.destroy()
	} else {
		if err := d.create(); err != nil {
			return false
		}
		tx := d.store.Begin()
		if d.schema == nil {
			defer func() {
				if d.schema == nil {
					d.destroy()
					delete(f.dbs, name)
				}
			}()
		}
		defer tx.Rollback()
		if !tx.ApplyBatch(batch, ReplicaLimit) {
			return false
		}
		sc := storedSchema(d.store)
		if sc == nil || sc.Name != name || sc.Version < d.version() {
			return false
		}
		limit := int64(ReplicaLimit)
		if f.opts.Quota != nil {
			if q := f.opts.Quota(); q > 0 {
				limit = min(limit, q)
			}
		}
		if f.usageLocked() > limit || tx.Commit(true) != nil {
			return false
		}
		d.schema = sc
	}
	f.changed()
	r.generation = f.generation
	return true
}
