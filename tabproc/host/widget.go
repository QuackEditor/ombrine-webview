package host

import (
	"encoding/binary"
	"strconv"
	"sync/atomic"

	"browser/profile"
	"browser/profile/idb"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// One pending operation per app process. The mux has one handler worker.
// The origin is fixed by the parent and is never taken from the message.
type widgetStorageState struct {
	invalidated <-chan struct{}
	replica     *idb.Replica
	owner       broker.DocID
	busy        atomic.Bool
	client      broker.DocID
	op          byte
	buf         []byte
}

func (t *Tab) widgetStorage(m wire.Msg, r wire.Responder) {
	s := &t.storage
	rd := wire.NewReader(m.Payload)
	id, op := broker.DocID(rd.U64()), rd.U8()
	first, last := rd.Bool(), rd.Bool()
	part := rd.Bytes(proto.StorageChunk)
	if m.ID == 0 || rd.Done() != nil || t.o.Widget == "" || t.o.WidgetProfile == nil || op < proto.StorageLen || op > proto.StorageDeleteDB {
		r.Error("invalid app storage operation")
		return
	}
	if first {
		s.client, s.op, s.buf = id, op, nil
	}
	if s.client != id || s.op != op || len(s.buf)+len(part) > profile.MaxStorageBytes+4 {
		r.Error("invalid storage part")
		return
	}
	s.buf = append(s.buf, part...)
	if !last {
		r.Reply(proto.KWidgetStorage, nil)
		return
	}
	b := s.buf
	s.buf, s.op = nil, 0
	if len(b) < 4 || uint64(binary.LittleEndian.Uint32(b)) > uint64(len(b)-4) || !s.busy.CompareAndSwap(false, true) {
		r.Error("invalid storage request")
		return
	}
	out := r.Stream()
	if wire.StreamErr(out) != nil {
		s.busy.Store(false)
		r.Error("too many requests")
		return
	}
	go func() {
		defer out.Close(nil)
		defer s.busy.Store(false)
		d, ok := t.net.Docs.Get(id)
		if !ok || d.Origin != t.o.Widget.Origin() {
			return
		}
		area := t.o.WidgetProfile.LocalStorage(d.Origin)
		if area == nil {
			return
		}
		select {
		case <-s.invalidated:
			return
		default:
		}
		split := int(binary.LittleEndian.Uint32(b)) + 4
		k := string(b[4:split])
		var v string
		switch op {
		case proto.StorageSnapshot:
			info, installed := t.o.Loader.Widgets(d.Origin)
			if !installed || info.Online || info.Invalidated != s.invalidated {
				return
			}
			bucket := t.o.WidgetProfile.StorageBucket(profile.StorageKey{TopSite: d.Origin, Origin: d.Origin})
			if bucket == nil {
				return
			}
			data, replica := bucket.IndexedDB().Snapshot()
			if replica == nil {
				return
			}
			s.replica, s.owner = replica, id
			v = string(data)
		case proto.StorageCommit, proto.StorageDeleteDB:
			if s.replica == nil || s.owner != id {
				return
			}
			var data []byte
			if op == proto.StorageCommit {
				data = b[split:]
			}
			ok = s.replica.Apply(k, data)
		case proto.StorageLen:
			v = strconv.Itoa(area.Len())
		case proto.StorageKey:
			i, err := strconv.Atoi(k)
			if err != nil {
				return
			}
			v, ok = area.Key(i)
		case proto.StorageGet:
			v, ok = area.Get(k)
		case proto.StorageSet:
			ok = area.Set(k, string(b[split:])) == nil
		case proto.StorageRemove:
			area.Remove(k)
		case proto.StorageClear:
			area.Clear()
		}
		if ok {
			out.Write(append([]byte{1}, v...))
		} else {
			out.Write([]byte{0})
		}
	}()
}
