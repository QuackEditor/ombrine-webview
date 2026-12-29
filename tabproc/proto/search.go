package proto

import (
	"encoding/binary"

	"browser/internal/ddgsearch"
	"browser/tabproc/wire"
)

// SearchReq asks the browser for about:search's results page (terms,
// result offset): the browser makes the fixed request to the search
// endpoint, only for a search it started in this tab (host/search.go).
// Empty terms fetch nothing: the page without results (a history step
// back to it still gets its record).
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
	if r.Done() != nil {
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

// SearchHead starts a KSearch stream: the endpoint's status and the
// content type; the body follows.
type SearchHead struct {
	Status      uint16
	ContentType string
}

// SearchHeadLen is the fixed part of a SearchHead.
const SearchHeadLen = 4

// Encode returns the head (the stream's start).
func (h SearchHead) Encode() []byte {
	ct := h.ContentType
	if len(ct) > maxSearchType {
		ct = ""
	}
	b := binary.LittleEndian.AppendUint16(nil, h.Status)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(ct)))
	return append(b, ct...)
}

// DecodeSearchHead decodes the fixed part: the content type's length
// follows in n bytes.
func DecodeSearchHead(b [SearchHeadLen]byte) (h SearchHead, n int, err error) {
	h.Status = binary.LittleEndian.Uint16(b[:2])
	n = int(binary.LittleEndian.Uint16(b[2:]))
	if h.Status < 100 || h.Status > 599 || n > maxSearchType {
		return SearchHead{}, 0, ErrBad
	}
	return h, n, nil
}
