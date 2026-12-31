package host

import (
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type blobIdentity struct{ ns, origin, part string }
type browserBlob struct {
	owner *Tab
	doc   uint64
	key   blobIdentity
	data  []byte
	mime  string
}

var browserBlobs = struct {
	sync.Mutex
	entries map[string]*browserBlob
	bytes   int
	count   int
}{entries: map[string]*browserBlob{}}

type blobState struct {
	dead                atomic.Bool
	busy                atomic.Bool
	mu                  sync.Mutex
	entries             map[string]*browserBlob
	pending             *browserBlob
	size, offset, bytes int
	at                  time.Time
	count               int
}

func (t *Tab) blobKey(id uint64) (blobIdentity, bool) {
	if t.proc != nil {
		select {
		case <-t.proc.Done():
			return blobIdentity{}, false
		default:
		}
	}
	if t.blobs.dead.Load() {
		return blobIdentity{}, false
	}
	authority := broker.DocID(id)
	for i := 0; ; i++ {
		if i >= broker.MaxDocs {
			return blobIdentity{}, false
		}
		d, ok := t.net.Docs.Get(authority)
		if !ok {
			return blobIdentity{}, false
		}
		if d.BlobAuthority == 0 {
			break
		}
		authority = d.BlobAuthority
	}
	k, p, ok := t.net.Docs.CoordinationKey(authority)
	if !ok {
		if d, live := t.net.Docs.Get(authority); live && (d.Sandbox || d.Origin == "" || d.Origin == "null") {
			return blobIdentity{t.o.Profile.Namespace(), "null", "opaque:" + strconv.FormatUint(uint64(authority), 10)}, true
		}
	}
	return blobIdentity{t.o.Profile.Namespace(), k.Origin, p}, ok
}
func (t *Tab) blobLookup(u string, key *blobIdentity) (*browserBlob, bool) {
	u = strings.SplitN(u, "#", 2)[0]
	browserBlobs.Lock()
	e := browserBlobs.entries[u]
	browserBlobs.Unlock()
	if e == nil || e.key.ns != t.o.Profile.Namespace() || key != nil && e.key != *key {
		return nil, false
	}
	live, ok := e.owner.blobKey(e.doc)
	return e, ok && live == e.key
}

// All allocation and copying runs on one bounded job, outside the mux worker.
func (t *Tab) blobMessage(m wire.Msg, r wire.Responder) {
	q, e := proto.DecodeBlob(m.Payload)
	if e != nil || m.ID == 0 || !t.blobs.busy.CompareAndSwap(false, true) {
		r.Error("blob request refused")
		return
	}
	s := &t.blobs
	if time.Since(s.at) > time.Second {
		s.at = time.Now()
		s.count = 0
	}
	s.count += 1 + t.net.Docs.RecordCount()/32
	ok := s.count <= 16384
	if !ok {
		s.busy.Store(false)
		r.Error("blob rate limit")
		return
	}
	go func() {
		released := false
		defer func() {
			if !released {
				s.busy.Store(false)
			}
		}()
		key, ok := t.blobKey(q.Doc)
		if !ok {
			r.Error("blob document refused")
			return
		}
		reply := proto.Blob{Op: q.Op}
		switch q.Op {
		case proto.BlobBegin:
			for i := range len(q.MIME) {
				if q.MIME[i] < 32 || q.MIME[i] > 126 {
					r.Error("invalid blob MIME")
					return
				}
			}
			q.MIME = strings.ToLower(q.MIME)
			s.mu.Lock()
			charge := max(int(q.Size), 32)
			if s.dead.Load() || s.pending != nil || s.bytes+charge > proto.BlobLimit || len(s.entries) >= 8192 {
				s.mu.Unlock()
				r.Error("blob quota")
				return
			}
			// Reserve global and per-tab memory before allocation.
			browserBlobs.Lock()
			if browserBlobs.bytes+charge > 2<<30 || browserBlobs.count >= 1<<18 || len(browserBlobs.entries) >= 1<<18 {
				browserBlobs.Unlock()
				s.mu.Unlock()
				r.Error("blob quota")
				return
			}
			browserBlobs.bytes += charge
			browserBlobs.count++
			browserBlobs.Unlock()
			s.bytes += charge
			s.size = int(q.Size)
			s.offset = 0
			data := make([]byte, charge)
			runtime.AddCleanup(&data[0], releaseBlobAllocation, blobAllocation{t, charge})
			s.pending = &browserBlob{owner: t, doc: q.Doc, key: key, data: data[:int(q.Size)], mime: q.MIME}
			s.mu.Unlock()
		case proto.BlobAppend:
			s.mu.Lock()
			p := s.pending
			if p == nil || p.doc != q.Doc || int(q.Offset) != s.offset || len(q.Data) > s.size-s.offset {
				s.mu.Unlock()
				r.Error("blob chunk refused")
				return
			}
			copy(p.data[s.offset:], q.Data)
			s.offset += len(q.Data)
			s.mu.Unlock()
		case proto.BlobFinish:
			s.mu.Lock()
			p := s.pending
			if p == nil || p.doc != q.Doc || s.offset != s.size || len(s.entries) >= 8192 || s.dead.Load() {
				s.mu.Unlock()
				r.Error("incomplete blob")
				return
			}
			var nonce [16]byte
			rand.Read(nonce[:])
			reply.URL = "blob:" + key.origin + "/" + hex.EncodeToString(nonce[:])
			if s.entries == nil {
				s.entries = map[string]*browserBlob{}
			}
			s.entries[reply.URL] = p
			s.pending = nil
			browserBlobs.Lock()
			if len(browserBlobs.entries) >= 1<<18 {
				browserBlobs.Unlock()
				delete(s.entries, reply.URL)
				s.mu.Unlock()
				r.Error("blob quota")
				return
			}
			browserBlobs.entries[reply.URL] = p
			browserBlobs.Unlock()
			s.mu.Unlock()
		case proto.BlobAlias:
			b, ok := t.blobLookup(q.URL, &key)
			if !ok || b.owner != t {
				r.Error("blob alias refused")
				return
			}
			s.mu.Lock()
			if len(s.entries) >= 8192 || s.dead.Load() {
				s.mu.Unlock()
				r.Error("blob quota")
				return
			}
			var nonce [16]byte
			rand.Read(nonce[:])
			reply.URL = "blob:" + key.origin + "/" + hex.EncodeToString(nonce[:])
			alias := &browserBlob{owner: t, doc: q.Doc, key: key, data: b.data, mime: b.mime}
			browserBlobs.Lock()
			if len(browserBlobs.entries) >= 1<<18 {
				browserBlobs.Unlock()
				s.mu.Unlock()
				r.Error("blob quota")
				return
			}
			browserBlobs.entries[reply.URL] = alias
			browserBlobs.Unlock()
			if s.entries == nil {
				s.entries = map[string]*browserBlob{}
			}
			s.entries[reply.URL] = alias
			s.mu.Unlock()
		case proto.BlobAbort:
			s.mu.Lock()
			if s.pending != nil && s.pending.doc == q.Doc {
				t.dropPendingBlobLocked()
			}
			s.mu.Unlock()
		case proto.BlobAccess, proto.BlobRead, proto.BlobRevoke:
			b, ok := t.blobLookup(q.URL, &key)
			if !ok {
				r.Error("blob not found")
				return
			}
			if q.Op == proto.BlobRevoke {
				b.owner.removeBlob(strings.SplitN(q.URL, "#", 2)[0])
			} else if q.Op == proto.BlobRead {
				if int(q.Offset) > len(b.data) {
					r.Error("blob offset refused")
					return
				}
				reply.Size = uint32(len(b.data))
				reply.MIME = b.mime
				reply.Data = b.data[int(q.Offset):min(int(q.Offset)+proto.BlobChunk, len(b.data))]
			}
		default:
			r.Error("blob operation refused")
			return
		}
		encoded := reply.Encode()
		released = true
		s.busy.Store(false)
		r.Reply(proto.KBlob, encoded)
	}()
}

// Account the backing allocation until its last user (including a blocked
// broker response or download) drops it. Revoking a URL must not let a child
// refill its quota while earlier response writers still pin the old bytes.
// Allocations are at least 32 bytes to avoid the runtime tiny-allocation batch.
type blobAllocation struct {
	owner *Tab
	bytes int
}

func releaseBlobAllocation(a blobAllocation) {
	s := &a.owner.blobs
	s.mu.Lock()
	s.bytes -= a.bytes
	browserBlobs.Lock()
	browserBlobs.bytes -= a.bytes
	browserBlobs.count--
	browserBlobs.Unlock()
	s.mu.Unlock()
}
func (t *Tab) dropPendingBlobLocked() { t.blobs.pending = nil }
func (t *Tab) removeBlob(u string) {
	s := &t.blobs
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries[u] != nil {
		delete(s.entries, u)
		browserBlobs.Lock()
		delete(browserBlobs.entries, u)
		browserBlobs.Unlock()
	}
}

// Removal immediately denies lookup; this bounded sweep releases storage even
// when a compromised child never runs its teardown callbacks.
func (t *Tab) sweepBlobs(all bool) {
	s := &t.blobs
	if all {
		s.dead.Store(true)
	}
	s.mu.Lock()
	var gone []string
	live := func(e *browserBlob) bool {
		d, ok := t.net.Docs.Get(broker.DocID(e.doc))
		if !ok {
			return false
		}
		if e.key.origin == "null" {
			return d.Origin == "" || d.Origin == "null" || d.Sandbox
		}
		return d.Origin == e.key.origin && !d.Sandbox
	}
	for u, e := range s.entries {
		if all || !live(e) {
			gone = append(gone, u)
		}
	}
	if s.pending != nil && (all || !live(s.pending)) {
		t.dropPendingBlobLocked()
	}
	s.mu.Unlock()
	for _, u := range gone {
		t.removeBlob(u)
	}
}
func (t *Tab) fetchBlob(q netload.Request, src *broker.Doc) (*netload.Response, error) {
	var key *blobIdentity
	if src != nil {
		k, ok := t.blobKey(uint64(src.ID))
		if !ok && src.BlobPartition != "" && !src.Sandbox {
			org := src.Origin
			if org == "" {
				org = "null"
			}
			k = blobIdentity{t.o.Profile.Namespace(), org, src.BlobPartition}
			ok = true
		}
		if !ok {
			return nil, broker.ErrDenied
		}
		key = &k
	}
	e, ok := t.blobLookup(q.URL.String(), key)
	if !ok || q.Method != "" && q.Method != "GET" {
		return nil, broker.ErrDenied
	}
	// The broker fetch job is bounded by the existing per-tab network slots.
	body := e.data // immutable; avoid a full browser-side copy per fetch
	h := http.Header{"Content-Length": {strconv.Itoa(len(body))}, "Content-Type": {e.mime}}
	resp := &netload.Response{URL: q.URL, URLList: []*url.URL{q.URL}, Status: 200, StatusText: "OK", Header: h, Body: body}
	if m, ok := netload.ParseMIMEType(e.mime); ok {
		resp.MIMEType = m
		resp.ContentType = m.Essence()
		resp.Charset = m.Param("charset")
	}
	return resp, nil
}
func (t *Tab) watchBlobs() {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			t.sweepBlobs(false)
		case <-t.proc.Done():
			t.sweepBlobs(true)
			return
		}
	}
}

func (t *Tab) blobDocument(m wire.Msg, r wire.Responder) {
	if len(m.Payload) != 8 || m.ID == 0 {
		r.Error("invalid blob document")
		return
	}
	s := &t.blobs
	if time.Since(s.at) > time.Second {
		s.at = time.Now()
		s.count = 0
	}
	s.count += 64
	if s.count > 16384 {
		r.Error("blob document rate limit")
		return
	}
	rd := wire.NewReader(m.Payload)
	id, e := t.net.BlobDocument(broker.DocID(rd.U64()))
	if e != nil {
		r.Error("blob document refused")
		return
	}
	var w wire.Writer
	w.U64(uint64(id))
	r.Reply(proto.KBlobDocument, w.Out())
}
