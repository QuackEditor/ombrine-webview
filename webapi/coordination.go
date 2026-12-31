package webapi

import (
	"browser/js"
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
	ch.remote = func(v *sval) {
		b, err := encodeSval(v)
		if err == nil && len(b) <= 1<<20 {
			deliver(b)
		}
	}
	msgMu.Lock()
	bcRegistry[ch.key] = append(bcRegistry[ch.key], ch)
	msgMu.Unlock()
	send := func(b []byte) error {
		if len(b) > 1<<20 {
			return errors.New("channel message too large")
		}
		v, err := decodeBroadcast(b)
		if err != nil {
			return err
		}
		msgMu.Lock()
		dest := append([]*bcChannel(nil), bcRegistry[ch.key]...)
		closed := ch.closed
		msgMu.Unlock()
		if closed {
			return errors.New("channel closed")
		}
		for _, x := range dest {
			if x != ch {
				x.receiveRemote(v, len(b))
			}
		}
		return nil
	}
	return send, func() { msgMu.Lock(); ch.unregisterLocked(); msgMu.Unlock() }, nil
}

// receiveRemote queues a message from another process (size: its
// encoded bytes, charged to the receiving page until delivered).
func (ch *bcChannel) receiveRemote(v *sval, size int) {
	msgMu.Lock()
	if ch.closed {
		msgMu.Unlock()
		return
	}
	if ch.remote != nil {
		f := ch.remote
		msgMu.Unlock()
		f(v)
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
	// Reserve the message's size before queuing Go data outside JS (the
	// decoded form is about as large as the encoded one).
	charge := &netCharge{b: ch.w.netBudget(), n: 2*int64(size) + bcTaskBytes}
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
func decodeBroadcast(b []byte) (*sval, error) {
	if len(b) > 1<<20 {
		return nil, errBadValue
	}
	v, err := decodeSval(b)
	if err != nil {
		return nil, err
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
			return nil, errBadValue
		}
		todo = append(todo, x.vals...)
		if x.buf != nil {
			todo = append(todo, x.buf)
		}
	}
	return v, nil
}
