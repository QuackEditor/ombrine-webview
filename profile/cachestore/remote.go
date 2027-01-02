package cachestore

import (
	"browser/internal/storageipc"
	"encoding/json"
)

// NewRemote uses a document-authorized browser backend. Run/Reserve keep their
// local scheduling and body accounting; bodies use the chunked storage stream.
func NewRemote(call storageipc.Call) *Storage { s := New(Options{}); s.remote = call; return s }

// CacheID has an opaque wire representation; the browser additionally checks
// ownership against the document's retained cache handles.
func (id CacheID) MarshalJSON() ([]byte, error) { return json.Marshal([2]uint64{id.id, id.epoch}) }
func (id *CacheID) UnmarshalJSON(b []byte) error {
	var v [2]uint64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	id.id, id.epoch = v[0], v[1]
	return nil
}

// RemoteMatch limits bytes before query loads response bodies.
func (s *Storage) RemoteMatch(id CacheID, req *Request, opts QueryOptions, limit int, bodies bool) ([]Entry, error) {
	s.access()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.ensure(); e != nil {
		return nil, e
	}
	c := s.cacheOf(id)
	if c == nil {
		return nil, nil
	}
	budget := int64(MaxResultBytes - (512 << 10))
	hs, e := s.query(c, req, opts, limit, bodies, &budget)
	if e != nil {
		return nil, e
	}
	out := make([]Entry, len(hs))
	for i, h := range hs {
		out[i] = h.meta.Entry
		if out[i].Response.Type == "opaque" || out[i].Response.Type == "opaqueredirect" {
			out[i].Response.Body = nil
		}
	}
	return out, nil
}
func (s *Storage) RemoteMatchAny(name string, has bool, req *Request, opts QueryOptions) (*Entry, error) {
	s.access()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.ensure(); e != nil {
		return nil, e
	}
	list := s.caches
	if has {
		c := s.byName[name]
		if c == nil {
			return nil, nil
		}
		list = []*cache{c}
	}
	budget := int64(MaxResultBytes - (512 << 10))
	for _, c := range list {
		hs, e := s.query(c, req, opts, 1, true, &budget)
		if e != nil {
			return nil, e
		}
		if len(hs) > 0 {
			entry := hs[0].meta.Entry
			if entry.Response.Type == "opaque" || entry.Response.Type == "opaqueredirect" {
				entry.Response.Body = nil
			}
			return &entry, nil
		}
	}
	return nil, nil
}
