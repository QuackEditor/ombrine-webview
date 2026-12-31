package idb

import (
	"browser/internal/storageipc"
	"encoding/json"
	"sync"
	"sync/atomic"
)

type remoteHandle struct {
	invoke storageipc.Call
	id     uint64
}

func (r *remoteHandle) call(m string, a ...any) ([]json.RawMessage, error) {
	return r.invoke(m, r.id, a...)
}

// RemoteEvent carries backend notifications; handles belong to one document.
type RemoteEvent struct {
	Kind                             string
	Request, Conn, Tx, Ack, Old, New uint64
	Deleting                         bool
	Error                            *Error
}
type RemoteClient struct {
	call     storageipc.Call
	mu       sync.Mutex
	requests map[uint64]*Request
	conns    map[uint64]*Conn
}

// NewRemote keeps backend state in the browser while retaining the ordinary bindings.
func NewRemote(call storageipc.Call) (*Factory, *RemoteClient) {
	c := &RemoteClient{call: call, requests: map[uint64]*Request{}, conns: map[uint64]*Conn{}}
	return &Factory{remote: &remoteHandle{invoke: call}, remoteClient: c}, c
}
func (c *RemoteClient) conn(id uint64, cb ConnCallbacks) *Conn {
	if id == 0 {
		return nil
	}
	v := c.conns[id]
	if v == nil {
		v = &Conn{remoteOwner: c, remote: &remoteHandle{c.call, id}, cb: cb}
		c.conns[id] = v
	}
	return v
}
func (c *RemoteClient) Deliver(e RemoteEvent) {
	c.mu.Lock()
	r := c.requests[e.Request]
	conn := c.conns[e.Conn]
	if r != nil && e.Conn != 0 {
		conn = c.conn(e.Conn, r.conncb)
	}
	if e.Kind == "success" || e.Kind == "error" {
		delete(c.requests, e.Request)
	}
	c.mu.Unlock()
	if r != nil {
		switch e.Kind {
		case "blocked":
			r.cb.Blocked(e.Old, e.New, e.Deleting)
		case "upgrade":
			r.cb.Upgrade(conn, &Txn{remote: &remoteHandle{c.call, e.Tx}, conn: conn, mode: VersionChange}, e.Old)
		case "success":
			r.cb.Success(conn, e.Old)
		case "error":
			r.cb.Error(e.Error)
		}
	}
	if conn != nil {
		switch e.Kind {
		case "version":
			conn.cb.VersionChange(e.Old, e.New, e.Deleting, func() { c.call("Ack", e.Ack) })
		case "forced":
			if conn.cb.ForcedClose != nil {
				conn.cb.ForcedClose()
			}
		}
	}
}
func (c *RemoteClient) open(name string, version uint64, cb RequestCallbacks, cc ConnCallbacks, deleting bool) *Request {
	c.mu.Lock()
	v, err := c.call("Open", 0, name, version, deleting)
	id := storageipc.Value[uint64](v, 0)
	r := &Request{remoteOwner: c, remote: &remoteHandle{c.call, id}, cb: cb, conncb: cc}
	if err == nil {
		c.requests[id] = r
	}
	c.mu.Unlock()
	if err != nil {
		go cb.Error(&Error{Name: "UnknownError", Message: err.Error()})
	}
	return r
}

// RemoteServer owns a bounded document's backend handles. Call and Close are
// serialized; callbacks only take mu and never wait for the renderer.
type RemoteServer struct {
	op      sync.Mutex
	mu      sync.Mutex
	f       *Factory
	codec   Codec
	send    func(RemoteEvent)
	handles map[uint64]any
	seq     uint64
	dead    bool
	staged  int
	budget  *atomic.Int64
	charges map[uint64]int64
}

func NewRemoteServer(f *Factory, codec Codec, send func(RemoteEvent)) *RemoteServer {
	return &RemoteServer{f: f, codec: codec, send: send, handles: map[uint64]any{}}
}
func (s *RemoteServer) add(v any) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead || len(s.handles) >= 256 {
		return 0
	}
	for id, x := range s.handles {
		if x == v {
			return id
		}
	}
	s.seq++
	s.handles[s.seq] = v
	return s.seq
}
func (s *RemoteServer) event(e RemoteEvent) {
	s.mu.Lock()
	dead := s.dead
	s.mu.Unlock()
	if !dead {
		s.send(e)
	}
}
func (s *RemoteServer) SetBudget(b *atomic.Int64) { s.budget = b; s.charges = map[uint64]int64{} }
func (s *RemoteServer) Close() {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	s.dead = true
	if s.budget != nil {
		for _, n := range s.charges {
			s.budget.Add(-n)
		}
		s.charges = nil
	}
	h := s.handles
	s.handles = map[uint64]any{}
	s.mu.Unlock()
	for _, v := range h {
		if c, ok := v.(*remoteCursor); ok && s.budget != nil {
			s.budget.Add(-c.charge)
		}
		if t, ok := v.(*Txn); ok {
			t.Abort()
		}
	}
	for _, v := range h {
		switch x := v.(type) {
		case *Conn:
			x.Close()
		case *Request:
			x.Done()
		case *remoteAck:
			x.fn()
		}
	}
}

type remoteCursor struct {
	charge int64
	txn    uint64
	pos    Record
	args   []json.RawMessage
}
type remoteAck struct{ fn func() }

func (s *RemoteServer) Call(method string, id uint64, args ...json.RawMessage) ([]json.RawMessage, error) {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	v := s.handles[id]
	dead := s.dead
	n := len(s.handles)
	s.mu.Unlock()
	if dead {
		return nil, storageipc.ErrLimit
	}
	if method == "Open" {
		if id != 0 || len(args) != 3 || n > 240 {
			return nil, storageipc.ErrLimit
		}
		name := storageipc.Value[string](args, 0)
		ver := storageipc.Value[uint64](args, 1)
		del := storageipc.Value[bool](args, 2)
		if len(name) > 16384 {
			return nil, storageipc.ErrLimit
		}
		// Reserve the request identity before synchronous callbacks.
		marker := &Request{}
		rid := s.add(marker)
		var connectionID atomic.Uint64
		var finalized atomic.Bool
		cb := RequestCallbacks{
			Blocked: func(o, n uint64, d bool) {
				s.event(RemoteEvent{Kind: "blocked", Request: rid, Old: o, New: n, Deleting: d})
			},
			Upgrade: func(c *Conn, t *Txn, o uint64) {
				t.readLimit = 1 << 20
				t.setRemoteMemoryBudget(s.budget)
				ci, ti := s.add(c), s.add(t)
				connectionID.Store(ci)
				if ci == 0 || ti == 0 {
					t.Abort()
					c.Close()
					return
				}
				s.event(RemoteEvent{Kind: "upgrade", Request: rid, Conn: ci, Tx: ti, Old: o})
			},
			Success: func(c *Conn, o uint64) {
				finalized.Store(true)
				s.mu.Lock()
				delete(s.handles, rid)
				s.mu.Unlock()
				var ci uint64
				if c != nil {
					ci = s.add(c)
					connectionID.Store(ci)
				}
				s.event(RemoteEvent{Kind: "success", Request: rid, Conn: ci, Old: o})
			},
			Error: func(e *Error) {
				finalized.Store(true)
				s.mu.Lock()
				delete(s.handles, rid)
				s.mu.Unlock()
				s.event(RemoteEvent{Kind: "error", Request: rid, Error: e})
			},
		}
		cc := ConnCallbacks{ForcedClose: func() { s.event(RemoteEvent{Kind: "forced", Conn: connectionID.Load()}) }, VersionChange: func(o, n uint64, d bool, ack func()) {
			a := s.add(&remoteAck{ack})
			if a == 0 {
				ack()
				return
			}
			ci := connectionID.Load()
			s.event(RemoteEvent{Kind: "version", Conn: ci, Ack: a, Old: o, New: n, Deleting: d})
		}}
		var r *Request
		if del {
			r = s.f.DeleteDatabase(name, cb)
		} else {
			r = s.f.Open(name, ver, s.codec, cb, cc)
		}
		s.mu.Lock()
		if !finalized.Load() {
			s.handles[rid] = r
		}
		s.mu.Unlock()
		b, _ := json.Marshal(rid)
		return []json.RawMessage{b}, nil
	}
	if method == "Ack" {
		a, ok := v.(*remoteAck)
		if !ok {
			return nil, storageipc.ErrLimit
		}
		a.fn()
		s.mu.Lock()
		delete(s.handles, id)
		s.mu.Unlock()
		return nil, nil
	}
	if id == 0 {
		if method != "Databases" && method != "Usage" {
			return nil, storageipc.ErrLimit
		}
		return storageipc.Invoke(s.f, method, args)
	}
	if method == "Transaction" {
		c, ok := v.(*Conn)
		if !ok || len(args) != 2 || n > 240 {
			return nil, storageipc.ErrLimit
		}
		stores := storageipc.Value[[]string](args, 0)
		mode := storageipc.Value[Mode](args, 1)
		if len(stores) > 128 || mode > ReadWrite {
			return nil, storageipc.ErrLimit
		}
		t, err := c.Transaction(stores, mode, nil)
		if err != nil {
			return nil, err
		}
		t.readLimit = 1 << 20
		t.setRemoteMemoryBudget(s.budget)
		tid := s.add(t)
		if tid == 0 {
			t.Abort()
			return nil, storageipc.ErrLimit
		}
		b, _ := json.Marshal(tid)
		return []json.RawMessage{b}, nil
	}
	allowed := false
	switch v.(type) {
	case *Conn:
		allowed = method == "Name" || method == "Version" || method == "Schema" || method == "Close" || method == "Closed"
	case *Request:
		allowed = method == "Done"
	case *Txn:
		switch method {
		case "Started", "Commit", "Abort", "Finished", "Schema", "CreateStore", "DeleteStore", "RenameStore", "CreateIndex", "DeleteIndex", "RenameIndex", "Put", "Delete", "Clear", "Get", "GetAll", "Count", "Iterate":
			allowed = true
		}
	}
	if !allowed {
		return nil, storageipc.ErrLimit
	}
	if method == "Schema" || method == "CreateStore" || method == "CreateIndex" {
		var d *database
		switch x := v.(type) {
		case *Conn:
			d = x.d
		case *Txn:
			d = x.d
		}
		if d != nil {
			d.f.lock()
			n := 0
			size := 0
			if d.schema != nil {
				for _, st := range d.schema.Stores {
					n++
					size += len(st.Name)
					for _, p := range st.KeyPath.Paths {
						size += len(p)
					}
					for _, ix := range st.Indexes {
						n++
						size += len(ix.Name)
						for _, p := range ix.KeyPath.Paths {
							size += len(p)
						}
					}
				}
			}
			d.f.unlock()
			if n >= 1024 || size > 128<<10 {
				return nil, storageipc.ErrLimit
			}
		}
	}
	// A per-document staging bound is charged before decoding values.
	if method == "Put" || method == "CreateStore" || method == "CreateIndex" || method == "RenameStore" || method == "RenameIndex" {
		if method == "Put" && len(args) != 4 {
			return nil, storageipc.ErrLimit
		}
		if s.budget != nil {
			charge := int64(1024)
			for _, a := range args {
				charge += int64(4 * len(a))
			}
			if s.budget.Add(charge) > 32<<20 {
				s.budget.Add(-charge)
				return nil, &Error{Name: "QuotaExceededError", Message: "Transport staging limit"}
			}
			s.charges[id] += charge
		}
		for _, a := range args {
			s.staged += len(a)
		}
		if s.budget == nil && s.staged > 32<<20 {
			return nil, &Error{Name: "QuotaExceededError", Message: "Transport staging limit"}
		}
	}
	if method == "Iterate" {
		t, ok := v.(*Txn)
		if !ok || len(args) != 8 {
			return nil, storageipc.ErrLimit
		}
		var pos *Record
		if storageipc.Decode(args[3], &pos) != nil {
			return nil, storageipc.ErrLimit
		}
		var cursor *remoteCursor
		var cid uint64
		if pos != nil {
			cid = pos.RemoteCursor
			s.mu.Lock()
			x := s.handles[cid]
			s.mu.Unlock()
			cursor, ok = x.(*remoteCursor)
			if !ok || cursor.txn != id {
				return nil, storageipc.ErrLimit
			}
			raw, e := json.Marshal(cursor.pos)
			if e != nil {
				return nil, e
			}
			args[3] = raw
			args[0], args[1], args[2], args[7] = cursor.args[0], cursor.args[1], cursor.args[2], cursor.args[3]
		} else if n >= 240 {
			return nil, storageipc.ErrLimit
		}
		t.readError = nil
		out, e := storageipc.Invoke(t, method, args)
		if e != nil {
			return nil, e
		}
		if t.readError != nil {
			return nil, t.readError
		}
		rec := storageipc.Value[Record](out, 0)
		found := storageipc.Value[bool](out, 1)
		if found {
			if cursor == nil {
				cursor = &remoteCursor{txn: id, args: []json.RawMessage{args[0], args[1], args[2], args[7]}}
			}
			rec.RemoteCursor = cid
			saved := rec
			saved.Value = nil
			cost, e := storageipc.Measure(struct {
				Pos  Record
				Args []json.RawMessage
			}{saved, cursor.args})
			if e != nil {
				return nil, e
			}
			if s.budget != nil {
				next := int64(cost + 1024)
				delta := next - cursor.charge
				if s.budget.Add(delta) > 32<<20 {
					s.budget.Add(-delta)
					return nil, storageipc.ErrLimit
				}
				cursor.charge = next
			}
			if cid == 0 {
				cid = s.add(cursor)
				if cid == 0 {
					if s.budget != nil {
						s.budget.Add(-cursor.charge)
					}
					return nil, storageipc.ErrLimit
				}
			}
			rec.RemoteCursor = cid
			cursor.pos = rec
			cursor.pos.Value = nil
			raw, e := storageipc.Encode(rec)
			if e != nil {
				return nil, e
			}
			out[0] = raw
		} else if cid != 0 {
			if s.budget != nil {
				s.budget.Add(-cursor.charge)
			}
			s.mu.Lock()
			delete(s.handles, cid)
			s.mu.Unlock()
		}
		return out, nil
	}
	if method == "GetAll" {
		return nil, storageipc.ErrLimit
	} // client expands this into bounded cursor steps
	if t, ok := v.(*Txn); ok {
		t.readError = nil
	}
	out, err := storageipc.Invoke(v, method, args)
	if t, ok := v.(*Txn); ok && t.readError != nil {
		return nil, t.readError
	}
	finished := err == nil
	if t, ok := v.(*Txn); ok && t.Finished() {
		finished = true
	}
	if finished && (method == "Done" || method == "Abort" || method == "Commit" || method == "Close") {
		if s.budget != nil {
			s.budget.Add(-s.charges[id])
			delete(s.charges, id)
		}
		s.mu.Lock()
		delete(s.handles, id)
		for h, x := range s.handles {
			if c, ok := x.(*remoteCursor); ok && c.txn == id {
				if s.budget != nil {
					s.budget.Add(-c.charge)
				}
				delete(s.handles, h)
			}
		}
		s.mu.Unlock()
	}
	return out, err
}

func (k Key) ValidRemote() bool     { return k.Valid() }
func (k KeyPath) ValidRemote() bool { return k.Valid() && len(k.Paths) <= 128 }

// Keys use their binary order encoding on the wire, preserving infinities and
// UTF-16 strings without depending on JSON number or Unicode normalization.
func (k Key) MarshalJSON() ([]byte, error) {
	if k.Type == KeyInvalid {
		return []byte("null"), nil
	}
	if !k.Valid() {
		return nil, storageipc.ErrLimit
	}
	return json.Marshal(k.Encode())
}
func (k *Key) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*k = Key{}
		return nil
	}
	var raw []byte
	if e := json.Unmarshal(b, &raw); e != nil {
		return e
	}
	if len(raw) > 64<<10 {
		return storageipc.ErrLimit
	}
	v, n, e := DecodeKey(raw)
	if e != nil {
		return e
	}
	if n != len(raw) {
		return storageipc.ErrLimit
	}
	*k = v
	return nil
}
