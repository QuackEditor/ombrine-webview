package host

import (
	"sync"
	"sync/atomic"

	"browser/profile"
	"browser/tabproc/broker"
)

// SessionStorage belongs to a browser tab, rather than a tab process. Keep the
// same instance in Options when replacing a crashed or discarded process. It
// must not be shared by independent tabs. Its zero value is ready to use.
// Areas are bounded by both their individual Web Storage quota and their count.
type SessionStorage struct {
	buckets        map[string]*browserMemoryBucket
	bucketBytes    atomic.Int64
	mu             sync.Mutex
	areas          map[string]*profile.Storage
	sizes          map[*profile.Storage]int
	bytes, entries int
}

const (
	maxSessionAreas     = 16
	maxSessionBytes     = 32 << 20
	maxSessionEntries   = 16384
	maxSessionAuthority = 32 << 10
)

func (s *SessionStorage) area(key string) *profile.Storage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.areas[key]; a != nil {
		return a
	}
	if len(s.areas) >= maxSessionAreas {
		return nil
	}
	if s.areas == nil {
		s.areas = make(map[string]*profile.Storage)
		s.sizes = make(map[*profile.Storage]int)
	}
	a := profile.NewMemoryStorage(key)
	s.areas[key] = a
	return a
}

func (t *Tab) sessionAuthority(client uint64) (*profile.Storage, bool) {
	key, part, ok := t.net.Docs.CoordinationKey(broker.DocID(client))
	if !ok || t.o.Widget != "" {
		return nil, false
	}
	s := t.sessionState()
	namespace := ""
	if t.o.Profile != nil {
		namespace = t.o.Profile.Namespace()
	}
	if len(namespace)+len(key.Origin)+len(part)+2 > maxSessionAuthority {
		return nil, false
	}
	a := s.area(namespace + "\x00" + key.Origin + "\x00" + part)
	return a, a != nil
}

func (t *Tab) sessionState() *SessionStorage {
	if t.o.SessionStorage != nil {
		return t.o.SessionStorage
	}
	return &t.webStorage.session
}
