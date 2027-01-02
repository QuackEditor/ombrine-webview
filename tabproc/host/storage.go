package host

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webapi"
)

type webStorageState struct {
	bucketCount  int
	bucketStaged atomic.Int64
	session      SessionStorage
	mu           sync.Mutex
	docs         map[uint64]*storageEndpoint
	window       time.Time // mux worker only
	messages     int       // mux worker only
	buf          []byte    // mux worker only; at most one assembled request per tab
	busy         atomic.Bool
	queued       atomic.Int64
	watching     atomic.Int32
	resources    int
	// memory: the areas of documents under a cross-site ancestor, kept
	// for the tab's life as the browser process keeps them per page
	memory map[string]*profile.Storage
}

// maxMemoryAreas bounds a tab's cross-site-ancestor areas (each has the
// ordinary quota, held in the browser process).
const maxMemoryAreas = 16

type storageEndpoint struct {
	failed     chan struct{}
	failOnce   sync.Once
	budget     *atomic.Int64
	events     chan []byte
	bytes      int
	mu         sync.Mutex
	dead       bool
	sub        *profile.StorageSub
	sessionSub *profile.StorageSub
	channels   map[uint64]func([]byte) error
	cancels    map[uint64]func()
	bucket     *documentBucket
	coord      webapi.Coordination
}

func (e *storageEndpoint) enqueue(ev proto.StorageEvent) {
	if n := len(ev.Data) + 32; e.reserve(n) {
		e.push(ev.Encode(), n)
	}
}

// reserve charges n bytes to the endpoint and the tab before an event is
// encoded: an event over budget costs no encoding (a storage change is
// published to every subscriber on the writer's goroutine).
func (e *storageEndpoint) reserve(n int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dead || len(e.events) == cap(e.events) || e.bytes+n > 32<<20 {
		return false
	}
	if e.budget.Add(int64(n)) > 32<<20 {
		e.budget.Add(-int64(n))
		return false
	}
	e.bytes += n
	return true
}

// push queues an encoded event whose size n was reserved.
func (e *storageEndpoint) push(b []byte, n int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dead {
		return false // the endpoint's charges were returned when it died
	}
	select {
	case e.events <- b:
		d := len(b) - n // charge what the reader will return
		e.bytes += d
		e.budget.Add(int64(d))
		return true
	default:
		e.bytes -= n
		e.budget.Add(-int64(n))
		return false
	}
}

// storageChangeSize bounds the encoded size of a change event.
func storageChangeSize(c profile.StorageChange) int {
	return len(c.Key) + len(c.OldValue) + len(c.NewValue) + len(c.URL) + 96
}
func (t *Tab) storageAuthority(client uint64) (*profile.Storage, webapi.Coordination, bool) {
	key, part, ok := t.net.Docs.CoordinationKey(broker.DocID(client))
	if !ok || t.o.Profile == nil || t.o.Widget != "" {
		return nil, nil, false
	}
	var area *profile.Storage
	if part == key.TopSite {
		area = t.o.Profile.LocalStorageFor(key)
	} else {
		s := &t.webStorage
		s.mu.Lock()
		id := key.Origin + "\x00" + part
		if area = s.memory[id]; area == nil && len(s.memory) < maxMemoryAreas {
			if s.memory == nil {
				s.memory = map[string]*profile.Storage{}
			}
			area = profile.NewMemoryStorage(key.Origin)
			s.memory[id] = area
		}
		s.mu.Unlock()
	}
	return area, webapi.SharedCoordination(t.o.Profile.Namespace(), key.Origin, part), area != nil
}
func (t *Tab) storageWatch(m wire.Msg, r wire.Responder) {
	rd := wire.NewReader(m.Payload)
	client := rd.U64()
	if rd.Done() != nil || m.ID == 0 {
		r.Error("invalid storage watch")
		return
	}
	s := &t.webStorage
	if s.watching.Add(1) > proto.MaxCoordination {
		s.watching.Add(-1)
		r.Error("storage limit")
		return
	}
	out := r.Stream()
	if wire.StreamErr(out) != nil {
		s.watching.Add(-1)
		return
	}
	go func() {
		defer s.watching.Add(-1)
		defer out.Close(nil)
		area, coord, ok := t.storageAuthority(client)
		if !ok {
			return
		}
		s.mu.Lock()
		if s.docs == nil {
			s.docs = map[uint64]*storageEndpoint{}
		}
		if s.docs[client] != nil {
			s.mu.Unlock()
			return
		}
		e := &storageEndpoint{failed: make(chan struct{}), budget: &s.queued, events: make(chan []byte, 64), channels: map[uint64]func([]byte) error{}, cancels: map[uint64]func(){}, coord: coord}
		e.sub = area.Subscribe(func(c profile.StorageChange) {
			if _, _, ok := t.net.Docs.CoordinationKey(broker.DocID(client)); !ok {
				return
			}
			if n := storageChangeSize(c); e.reserve(n) {
				e.push(proto.StorageEvent{Kind: proto.StorageWatch, Data: proto.EncodeStorageChange(c)}.Encode(), n)
			}
		})
		if area, ok := t.sessionAuthority(client); ok {
			e.sessionSub = area.Subscribe(func(c profile.StorageChange) {
				if _, _, ok := t.net.Docs.CoordinationKey(broker.DocID(client)); !ok {
					return
				}
				if n := storageChangeSize(c); e.reserve(n) {
					e.push(proto.StorageEvent{Kind: proto.SessionWatch, Data: proto.EncodeStorageChange(c)}.Encode(), n)
				}
			})
		}
		s.docs[client] = e
		s.mu.Unlock()
		defer func() {
			e.sub.Cancel()
			if e.sessionSub != nil {
				e.sessionSub.Cancel()
			}
			s.mu.Lock()
			delete(s.docs, client)
			e.mu.Lock()
			e.dead = true
			e.budget.Add(-int64(e.bytes))
			e.bytes = 0
			e.mu.Unlock()
			if e.bucket != nil {
				e.bucket.close()
				s.bucketCount--
			}
			for _, cancel := range e.cancels {
				cancel()
			}
			s.resources -= len(e.cancels)
			s.mu.Unlock()
		}()
		ctx, cancel := t.net.WatchDocument(context.Background(), broker.DocID(client))
		defer cancel()
		stop := context.AfterFunc(ctx, func() { wire.AbortStream(out, ctx.Err()) })
		defer stop()
		go func() {
			select {
			case <-e.failed:
				cancel()
			case <-r.Canceled():
				cancel()
			case <-t.proc.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
		if _, err := out.Write([]byte{1}); err != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-e.events:
				if _, _, ok := t.storageAuthority(client); !ok {
					return
				}
				head := binary.LittleEndian.AppendUint32(nil, uint32(len(b)))
				if _, err := out.Write(append(head, b...)); err != nil {
					return
				}
				e.mu.Lock()
				e.bytes -= len(b)
				e.budget.Add(-int64(len(b)))
				e.mu.Unlock()
			}
		}
	}()
}
func (t *Tab) webStorageCall(m wire.Msg, r wire.Responder) {
	s := &t.webStorage
	now := time.Now()
	if now.Sub(s.window) >= time.Second {
		s.window = now
		s.messages = 0
	}
	if s.messages >= 8192 {
		s.buf = nil
		r.Error("storage rate limit")
		return
	}
	s.messages++
	rd := wire.NewReader(m.Payload)
	first, last := rd.Bool(), rd.Bool()
	b := rd.Bytes(proto.StorageChunk)
	if m.ID == 0 || rd.Done() != nil || s.busy.Load() {
		r.Error("invalid storage chunk")
		return
	}
	if first {
		s.buf = nil
	}
	if len(s.buf)+len(b) > profile.MaxStorageBytes+1024 {
		s.buf = nil
		r.Error("storage limit")
		return
	}
	s.buf = append(s.buf, b...)
	if !last {
		r.Reply(proto.KWebStorage, nil)
		return
	}
	data := s.buf
	s.buf = nil
	// Check the fixed authority header before decoding attacker-sized strings.
	if len(data) < 8 {
		r.Error("invalid storage request")
		return
	}
	if _, _, ok := t.net.Docs.CoordinationKey(broker.DocID(binary.LittleEndian.Uint64(data))); !ok {
		r.Error("storage denied")
		return
	}
	if !s.busy.CompareAndSwap(false, true) {
		r.Error("storage busy")
		return
	}
	out := r.Stream()
	if wire.StreamErr(out) != nil {
		s.busy.Store(false)
		return
	}
	go func() {
		defer out.Close(nil)
		// Clear admission before EOF lets a synchronous client issue its next call.
		defer s.busy.Store(false)
		q, err := proto.DecodeStorageRequest(data)
		if err != nil {
			out.Write([]byte{0})
			return
		}
		v, err := t.storageOperation(q)
		if err != nil {
			out.Write([]byte{0})
			return
		}
		out.Write(append([]byte{1}, v...))
	}()
}
func (t *Tab) storageOperation(q proto.StorageRequest) ([]byte, error) {
	area, _, ok := t.storageAuthority(q.Client)
	if !ok {
		return nil, broker.ErrDenied
	}
	if q.Op == proto.BucketCall {
		return t.bucketOperation(q)
	}
	s := &t.webStorage
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.docs[q.Client]
	if e == nil {
		return nil, broker.ErrDenied
	}
	var ss *SessionStorage
	session := q.Op >= proto.SessionLen && q.Op <= proto.SessionClear
	if session {
		var valid bool
		area, valid = t.sessionAuthority(q.Client)
		if !valid || e.sessionSub == nil {
			return nil, broker.ErrDenied
		}
		q.Op = q.Op - proto.SessionLen + proto.StorageLen
		ss = t.sessionState()
		ss.mu.Lock()
		defer ss.mu.Unlock()
	}
	// Endpoint maps are guarded by s.mu, including teardown.
	publish := func(c profile.StorageChange) {
		if d, ok := t.net.Docs.Get(broker.DocID(q.Client)); ok && d.URL != nil {
			c.URL = d.URL.String()
		}
		if session {
			e.sessionSub.Publish(c)
		} else {
			e.sub.Publish(c)
		}
	}
	switch q.Op {
	case proto.StorageLen:
		return []byte(strconv.Itoa(area.Len())), nil
	case proto.StorageKey:
		i, err := strconv.Atoi(q.Key)
		if err != nil {
			return nil, err
		}
		v, ok := area.Key(i)
		if !ok {
			return nil, errors.New("missing")
		}
		return []byte(v), nil
	case proto.StorageGet:
		v, ok := area.Get(q.Key)
		if !ok {
			return nil, errors.New("missing")
		}
		return []byte(v), nil
	case proto.StorageSet:
		if ss != nil {
			old, had := area.Get(q.Key)
			delta := len(q.Data) - len(old)
			if !had {
				delta += len(q.Key)
			}
			if ss.bytes+delta > maxSessionBytes || !had && ss.entries >= maxSessionEntries {
				return nil, profile.ErrQuotaExceeded
			}
		}
		old, had, err := area.Swap(q.Key, string(q.Data))
		if err != nil {
			return nil, err
		}
		if ss != nil {
			delta := len(q.Data) - len(old)
			if !had {
				delta += len(q.Key)
				ss.entries++
			}
			ss.bytes += delta
			ss.sizes[area] += delta
		}
		if !had || old != string(q.Data) {
			publish(profile.StorageChange{Key: q.Key, OldValue: old, NewValue: string(q.Data), OldNull: !had})
		}
		return append([]byte{boolByte(had)}, old...), nil
	case proto.StorageRemove:
		old, had := area.Take(q.Key)
		if had {
			if ss != nil {
				delta := len(q.Key) + len(old)
				ss.bytes -= delta
				ss.sizes[area] -= delta
				ss.entries--
			}
			publish(profile.StorageChange{Key: q.Key, OldValue: old, NewNull: true})
		}
		return append([]byte{boolByte(had)}, old...), nil
	case proto.StorageClear:
		if ss != nil {
			ss.bytes -= ss.sizes[area]
			ss.sizes[area] = 0
			ss.entries -= area.Len()
		}
		had := area.ClearAll()
		if had {
			publish(profile.StorageChange{KeyNull: true, OldNull: true, NewNull: true})
		}
		return []byte{boolByte(had)}, nil
	case proto.ChannelOpen:
		if len(q.Key) > 1<<16 || s.resources >= proto.MaxCoordination || e.cancels[q.Token] != nil {
			return nil, errors.New("channel limit")
		}
		send, cancel, err := e.coord.Channel(q.Key, func(b []byte) { e.enqueue(proto.StorageEvent{Token: q.Token, Kind: proto.ChannelSend, Data: b}) })
		if err != nil {
			return nil, err
		}
		e.channels[q.Token] = send
		e.cancels[q.Token] = cancel
		s.resources++
	case proto.ChannelSend:
		send := e.channels[q.Token]
		if send == nil {
			return nil, broker.ErrDenied
		}
		return nil, send(q.Data)
	case proto.ChannelClose, proto.LockCancel:
		if cancel := e.cancels[q.Token]; cancel != nil {
			cancel()
			delete(e.cancels, q.Token)
			s.resources--
			delete(e.channels, q.Token)
		}
	case proto.LockRequest:
		if len(q.Key) > 1<<16 || len(q.Data) != 3 || s.resources >= proto.MaxCoordination || e.cancels[q.Token] != nil {
			return nil, errors.New("lock limit")
		}
		if q.Data[1] > 1 || q.Data[2] > 1 {
			return nil, broker.ErrDenied
		}
		mode := "exclusive"
		if q.Data[0] == 1 {
			mode = "shared"
		} else if q.Data[0] != 0 {
			return nil, broker.ErrDenied
		}
		cancel, err := e.coord.Lock(q.Key, mode, q.Data[1] == 1, q.Data[2] == 1, func(code byte) {
			e.enqueue(proto.StorageEvent{Token: q.Token, Kind: proto.LockRequest, Data: []byte{code}})
		})
		if err != nil {
			return nil, err
		}
		e.cancels[q.Token] = cancel
		s.resources++
	case proto.LockQuery:
		h, p := e.coord.Query()
		return json.Marshal([2][]webapi.LockInfo{h, p})
	default:
		return nil, broker.ErrDenied
	}
	return nil, nil
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}
