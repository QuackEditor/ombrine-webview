package tab

import (
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webapi"
	"context"
	"errors"
	"strings"
	"time"
)

type blobProxy struct {
	t   *tab
	doc uint64
}

func (t *tab) blobFor(doc uint64) webapi.BlobURLs { return blobProxy{t, doc} }
func (c blobProxy) call(q proto.Blob) (proto.Blob, error) {
	q.Doc = c.doc
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, e := c.t.mux.Call(ctx, proto.KBlob, q.Encode())
	if e != nil {
		return proto.Blob{}, e
	}
	return proto.DecodeBlob(m.Payload)
}
func (c blobProxy) Create(b []byte, mime string) (string, error) {
	if len(b) > proto.BlobLimit || len(mime) > 1024 {
		return "", errors.New("blob quota exceeded")
	}
	if _, e := c.call(proto.Blob{Op: proto.BlobBegin, Size: uint32(len(b)), MIME: mime}); e != nil {
		return "", e
	}
	done := false
	defer func() {
		if !done {
			c.call(proto.Blob{Op: proto.BlobAbort})
		}
	}()
	for off := 0; off < len(b); off += proto.BlobChunk {
		if _, e := c.call(proto.Blob{Op: proto.BlobAppend, Offset: uint32(off), Data: b[off:min(off+proto.BlobChunk, len(b))]}); e != nil {
			return "", e
		}
	}
	q, e := c.call(proto.Blob{Op: proto.BlobFinish})
	done = e == nil
	return q.URL, e
}
func (c blobProxy) Revoke(u string) { c.call(proto.Blob{Op: proto.BlobRevoke, URL: u}) }
func (c blobProxy) Access(u string) bool {
	_, e := c.call(proto.Blob{Op: proto.BlobAccess, URL: u})
	return e == nil
}
func (c blobProxy) Read(u string) ([]byte, string, error) {
	u = strings.SplitN(u, "#", 2)[0]
	var out []byte
	mime := ""
	for {
		q, e := c.call(proto.Blob{Op: proto.BlobRead, URL: u, Offset: uint32(len(out))})
		if e != nil {
			return nil, "", e
		}
		if len(out) == 0 {
			out = make([]byte, 0, int(q.Size))
			mime = q.MIME
		}
		if int(q.Size) != cap(out) || len(q.Data) > cap(out)-len(out) {
			return nil, "", errors.New("invalid blob reply")
		}
		out = append(out, q.Data...)
		if len(out) == cap(out) {
			return out, mime, nil
		}
		if len(q.Data) == 0 {
			return nil, "", errors.New("short blob reply")
		}
	}
}

func (c blobProxy) Alias(u string) (string, error) {
	q, e := c.call(proto.Blob{Op: proto.BlobAlias, URL: u})
	return q.URL, e
}

func (t *tab) blobDocument(parent uint64) uint64 {
	if parent == 0 {
		return 0 // Never give an unidentified document the top document's authority.
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var w wire.Writer
	w.U64(parent)
	m, e := t.mux.Call(ctx, proto.KBlobDocument, w.Out())
	if e != nil {
		return 0
	}
	r := wire.NewReader(m.Payload)
	id := r.U64()
	if r.Done() != nil {
		return 0
	}
	return id
}

func (t *tab) localDocumentClient() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.topLocal {
		return t.top
	}
	return 0
}
