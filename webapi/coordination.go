package webapi

import (
	"browser/js"
	"browser/profile/idb"
	"bytes"
	"errors"
	"runtime"
	"sync"
)

// Coordination connects a document to browser-owned channel and lock state.
// Callbacks must enqueue without blocking. Cancel releases all endpoint state.
type Coordination interface {
	Channel(name string, deliver func([]byte)) (send func([]byte) error, cancel func(), err error)
	Lock(name, mode string, available, steal bool, deliver func(byte)) (cancel func(), err error)
	Query() (held, pending []LockInfo)
}
type LockInfo struct{ Name, Mode, Client string }

// SharedCoordination uses the same registries as ordinary in-process windows.
func SharedCoordination(namespace, org, partition string) Coordination {
	return sharedCoordination{namespace, org, partition, newUUID()}
}

type sharedCoordination struct{ ns, org, part, id string }

func (s sharedCoordination) Channel(name string, deliver func([]byte)) (func([]byte) error, func(), error) {
	ch := &bcChannel{key: bcKey{s.ns, s.org, s.part, name}}
	ch.remote = func(b []byte) { deliver(b) }
	msgMu.Lock()
	bcRegistry[ch.key] = append(bcRegistry[ch.key], ch)
	msgMu.Unlock()
	send := func(b []byte) error {
		if len(b) > 1<<20 {
			return errors.New("channel message too large")
		}
		msgMu.Lock()
		var dest []*bcChannel
		local := false
		for _, x := range bcRegistry[ch.key] {
			if x != ch && !x.closed {
				dest = append(dest, x)
				local = local || x.remote == nil
			}
		}
		closed := ch.closed
		msgMu.Unlock()
		if closed {
			return errors.New("channel closed")
		}
		// Other processes get the bytes as sent (each validates them); the
		// message is decoded once, and only for this process's own pages.
		var v *sval
		nodes := 0
		if local {
			var err error
			if v, nodes, err = decodeBroadcast(b); err != nil {
				return err
			}
		}
		for _, x := range dest {
			x.receiveRemote(b, v, nodes)
		}
		return nil
	}
	return send, func() { msgMu.Lock(); ch.unregisterLocked(); msgMu.Unlock() }, nil
}

// receiveRemote queues a message from another process: b as sent, v
// its decoded form of nodes values (nil when every receiver is remote).
// Its size is charged to a receiving page until delivered.
func (ch *bcChannel) receiveRemote(b []byte, v *sval, nodes int) {
	msgMu.Lock()
	if ch.closed {
		msgMu.Unlock()
		return
	}
	if ch.remote != nil {
		f := ch.remote
		msgMu.Unlock()
		f(b)
		return
	}
	if v == nil {
		msgMu.Unlock()
		return
	}
	if ch.pending >= maxPortQueue || ch.w.msgDead() {
		msgMu.Unlock()
		return
	}
	ch.pending++
	msgMu.Unlock()
	if ch.w.frozenNow() {
		ch.w.bfEvict("broadcastchannel-message")
		msgMu.Lock()
		ch.pending--
		msgMu.Unlock()
		return
	}
	// Reserve the message's size before queuing Go data outside JS: its
	// bytes and a bound on each decoded value's overhead.
	charge := &netCharge{b: ch.w.netBudget(), n: 2*int64(len(b)) + int64(nodes)*svalBytes + bcTaskBytes}
	if !charge.b.tryCharge(charge.n) {
		msgMu.Lock()
		ch.pending--
		msgMu.Unlock()
		return
	}
	guard := &bcPost{charge: charge}
	runtime.AddCleanup(guard, func(c *netCharge) { c.release() }, charge)
	if !ch.w.tryPost("posted-message", func() {
		msgMu.Lock()
		ch.pending--
		closed := ch.closed
		msgMu.Unlock()
		guard.charge.release()
		if !closed {
			ch.w.deliverMessage(ch, &message{data: v}, ch.w.origin(), js.Null)
		}
	}) {
		guard.charge.release()
		msgMu.Lock()
		ch.pending--
		msgMu.Unlock()
	}
}

func (s sharedCoordination) Lock(name, mode string, available, steal bool, deliver func(byte)) (func(), error) {
	if len(name) > 0 && name[0] == '-' {
		return nil, errors.New("reserved lock name")
	}
	if len(name) > maxLockNameLen || (mode != "exclusive" && mode != "shared") || (steal && (available || mode != "exclusive")) {
		return nil, errors.New("invalid lock")
	}
	key := lockKey{s.ns, s.org, s.part}
	lockManagers.mu.Lock()
	m := lockManagers.m[key]
	if m == nil {
		m = &lockManager{key: key, queues: map[string][]*lockReq{}}
		lockManagers.m[key] = m
	}
	cl := &lockClient{mgr: m, id: s.id, notify: func(_ *lockReq, code byte) { deliver(code) }}
	m.users++
	req := &lockReq{name: name, mode: mode, client: cl}
	var stolen []*lockReq
	if steal {
		keep := m.held[:0]
		for _, h := range m.held {
			if h.name == name {
				h.released = true
				h.client.count--
				stolen = append(stolen, h)
			} else {
				keep = append(keep, h)
			}
		}
		for i := len(keep); i < len(m.held); i++ {
			m.held[i] = nil
		}
		m.held = keep
	}
	unavailable := available && !m.grantable(req, false)
	if !unavailable {
		m.enqueue(req, steal)
		cl.count++
	}
	grants := m.process(name)
	lockManagers.mu.Unlock()
	for _, h := range stolen {
		if h.client.notify != nil {
			h.client.notify(h, 3)
		} else {
			h.client.w.Post("locks", func() { h.stolen = true; h.reject(h.client.w.ErrorValue(DOMErr("AbortError", "Lock stolen"))) })
		}
	}
	deliverGrants(grants)
	if unavailable {
		deliver(2)
	}
	var once sync.Once
	return func() { once.Do(cl.closed) }, nil
}
func (s sharedCoordination) Query() (held, pending []LockInfo) {
	lockManagers.mu.Lock()
	defer lockManagers.mu.Unlock()
	m := lockManagers.m[lockKey{s.ns, s.org, s.part}]
	if m == nil {
		return
	}
	bytes := 0
	for _, h := range m.held {
		bytes += len(h.name) + len(h.mode) + len(h.client.id) + 64
		if len(held) >= 1000 || bytes > 1<<20 {
			return
		}
		held = append(held, LockInfo{h.name, h.mode, h.client.id})
	}
	for _, n := range m.names {
		for _, r := range m.queues[n] {
			bytes += len(r.name) + len(r.mode) + len(r.client.id) + 64
			if len(held)+len(pending) >= 1000 || bytes > 1<<20 {
				return
			}
			pending = append(pending, LockInfo{r.name, r.mode, r.client.id})
		}
	}
	return
}

// The IPC form has tighter limits than an in-process structured clone.
func decodeBroadcast(b []byte) (*sval, int, error) {
	if len(b) > 1<<20 {
		return nil, 0, errBadValue
	}
	if len(b) < len(svMagic) || string(b[:len(svMagic)]) != svMagic {
		return nil, 0, errBadValue
	}
	d := &svDecoder{b: b, i: len(svMagic), ipc: true}
	v := d.value(0)
	if d.err != nil || d.i != len(b) {
		return nil, 0, errBadValue
	}
	seen := map[*sval]bool{}
	todo := []*sval{v}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if x == nil || seen[x] {
			continue
		}
		seen[x] = true
		if len(seen) > 10000 || x.length > 1<<20 || x.off > 1<<20 {
			return nil, 0, errBadValue
		}
		todo = append(todo, x.vals...)
		if x.buf != nil {
			todo = append(todo, x.buf)
		}
	}
	return v, len(seen), nil
}

// svalBytes bounds the memory of one decoded value beyond its bytes
// (the sval itself and a pointer in its parent).
const svalBytes = 256

// StorageIPCCodec supplies validated structured-clone operations to the browser.
func StorageIPCCodec() idb.Codec { return storageIPCCodec{} }

type storageIPCCodec struct{}

func (storageIPCCodec) ExtractKeys(v []byte, k idb.KeyPath, m bool) []idb.Key {
	if ValidateStorageIPC(v) != nil {
		return nil
	}
	return (idbCodec{}).ExtractKeys(v, k, m)
}
func (storageIPCCodec) NewKeyExtractor(reserve func(int) bool) func([]byte, idb.KeyPath, bool) ([]idb.Key, error) {
	extract := (idbCodec{}).NewKeyExtractor(reserve)
	// One record's value is checked once, not once per index (a value
	// decode for each of a thousand indexes is a gigabyte of churn).
	var checked []byte
	var checkErr error
	done := false
	return func(v []byte, k idb.KeyPath, m bool) ([]idb.Key, error) {
		if !done || !sameValue(checked, v) {
			if !done || !bytes.Equal(checked, v) {
				checkErr = ValidateStorageIPC(v)
			}
			checked, done = v, true // later calls with this slice skip the comparison
		}
		if checkErr != nil {
			return nil, checkErr
		}
		return extract(v, k, m)
	}
}
func (storageIPCCodec) InjectKey(v []byte, k idb.KeyPath, key idb.Key) ([]byte, error) {
	if e := ValidateStorageIPC(v); e != nil {
		return nil, e
	}
	v, e := (idbCodec{}).InjectKey(v, k, key)
	if e == nil {
		e = ValidateStorageIPC(v)
	}
	return v, e
}

// ValidateStorageIPC applies the same limits as cross-process BroadcastChannel.
func ValidateStorageIPC(b []byte) error { _, _, err := decodeBroadcast(b); return err }
