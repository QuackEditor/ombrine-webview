package proto

import (
	"encoding/binary"

	"browser/internal/ddgsearch"
	"browser/tabproc/wire"
)

// SearchReq asks the browser for about:search's results page (terms,
// result offset): the browser makes the fixed request to the search
// endpoint, only for a search it started in this tab (host/search.go).
type SearchReq struct{ Q, Offset string }

func (s SearchReq) Encode() []byte {
	var w wire.Writer
	w.Str(s.Q)
	w.Str(s.Offset)
	return w.Out()
}

func DecodeSearchReq(b []byte) (SearchReq, error) {
	r := wire.NewReader(b)
	s := SearchReq{Q: r.Str(ddgsearch.MaxQuery), Offset: r.Str(6)}
	if r.Done() != nil || s.Q == "" {
		return SearchReq{}, ErrBad
	}
	if q, off := ddgsearch.Clean(s.Q, s.Offset); q != s.Q || off != s.Offset {
		return SearchReq{}, ErrBad
	}
	return s, nil
}

// MaxSearchBody bounds a results page the browser passes on.
const MaxSearchBody = 2 << 20

// maxSearchType bounds the content type.
const maxSearchType = 256

// SearchHead starts a KSearch stream: the endpoint's status and content
// type; the body follows.
type SearchHead struct {
	Status      uint16
	ContentType string
}

// Encode returns the head with its length first (the stream's start).
func (h SearchHead) Encode() []byte {
	ct := h.ContentType
	if len(ct) > maxSearchType {
		ct = ""
	}
	b := binary.LittleEndian.AppendUint16(nil, h.Status)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(ct)))
	return append(b, ct...)
}

// DecodeSearchHeadLen returns the status and the content type's length
// from the stream's first 4 bytes.
func DecodeSearchHeadLen(b [4]byte) (status uint16, n int, err error) {
	status, n = binary.LittleEndian.Uint16(b[:2]), int(binary.LittleEndian.Uint16(b[2:]))
	if status < 100 || status > 599 || n > maxSearchType {
		return 0, 0, ErrBad
	}
	return status, n, nil
}
