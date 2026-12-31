package tab

import (
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"context"
	"sync"
	"time"
)

type hardwareCache struct {
	sync.Mutex
	docs  map[uint64][3]bool
	epoch uint64
}

func (t *tab) clearHardwarePolicy() {
	t.hardware.Lock()
	t.hardware.docs = nil
	t.hardware.epoch++
	t.hardware.Unlock()
}

// Browser decisions are cached by its unique document ID. Permission refreshes
// clear them; a new process starts empty. No tab-supplied origin is sent.
func (t *tab) hardwarePolicy(id uint64) (bool, bool, bool) {
	if id == 0 {
		return false, false, false
	}
	t.hardware.Lock()
	v, ok := t.hardware.docs[id]
	epoch := t.hardware.epoch
	t.hardware.Unlock()
	if ok {
		return v[0], v[1], v[2]
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := t.mux.Call(ctx, proto.KHardwarePolicy, proto.EncodeHardwarePolicy(id))
	if err != nil {
		return false, false, false
	}
	g, d, e, err := proto.DecodeHardwareDecision(m.Payload)
	if err != nil {
		return false, false, false
	}
	t.hardware.Lock()
	if t.hardware.epoch != epoch {
		t.hardware.Unlock()
		return false, false, false
	}
	if len(t.hardware.docs) >= broker.MaxDocs {
		t.hardware.docs = nil
	}
	if t.hardware.docs == nil {
		t.hardware.docs = make(map[uint64][3]bool)
	}
	t.hardware.docs[id] = [3]bool{g, d, e}
	t.hardware.Unlock()
	return g, d, e
}
