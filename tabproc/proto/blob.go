package proto

import "browser/tabproc/wire"

const BlobChunk = 64 << 10
const BlobLimit = 512 << 20

// A single bounded chunk; no claimed origin, namespace or partition.
type Blob struct {
	Op           uint8
	Doc          uint64
	URL, MIME    string
	Size, Offset uint32
	Data         []byte
}

const (
	BlobBegin = 1 + iota
	BlobAppend
	BlobFinish
	BlobRead
	BlobAccess
	BlobRevoke
	BlobAbort
	BlobAlias
)

func (q Blob) Encode() []byte {
	if len(q.URL) > 16384 || len(q.MIME) > 1024 || len(q.Data) > BlobChunk || q.Size > BlobLimit || q.Offset > BlobLimit {
		return nil
	}
	var w wire.Writer
	w.U8(q.Op)
	w.U64(q.Doc)
	w.Str(q.URL)
	w.Str(q.MIME)
	w.U32(q.Size)
	w.U32(q.Offset)
	w.Bytes(q.Data)
	return w.Out()
}
func DecodeBlob(b []byte) (Blob, error) {
	if len(b) > BlobChunk+18000 {
		return Blob{}, ErrBad
	}
	r := wire.NewReader(b)
	q := Blob{Op: r.U8(), Doc: r.U64(), URL: r.Str(16384), MIME: r.Str(1024), Size: r.U32(), Offset: r.U32(), Data: r.Bytes(BlobChunk)}
	if r.Done() != nil || q.Op < BlobBegin || q.Op > BlobAlias || q.Size > BlobLimit || q.Offset > BlobLimit {
		return Blob{}, ErrBad
	}
	return q, nil
}
