package proto

import (
	"browser/netload"
	"browser/tabproc/wire"
	"encoding/binary"
	"io"
	"unicode/utf8"
)

const WSChunkSize = 64 << 10

type WebSocketOpen struct {
	Client    uint64
	URL       string
	Protocols []string
}

func (q WebSocketOpen) Encode() []byte {
	var w wire.Writer
	w.U64(q.Client)
	w.Str(q.URL)
	w.U32(uint32(len(q.Protocols)))
	for _, p := range q.Protocols {
		w.Str(p)
	}
	return w.Out()
}
func DecodeWebSocketOpen(b []byte) (WebSocketOpen, error) {
	r := wire.NewReader(b)
	q := WebSocketOpen{Client: r.U64(), URL: r.Str(maxURL)}
	n := r.U32()
	if n > 128 {
		return q, ErrBad
	}
	for range n {
		q.Protocols = append(q.Protocols, r.Str(1024))
	}
	if r.Done() != nil || q.Client == 0 {
		return q, ErrBad
	}
	return q, nil
}
func EncodeWebSocketInfo(id uint64, v netload.WebSocketInfo) []byte {
	var w wire.Writer
	w.U64(id)
	w.Str(v.URL)
	w.Str(v.Protocol)
	w.Str(v.Extensions)
	return w.Out()
}
func DecodeWebSocketInfo(b []byte) (uint64, netload.WebSocketInfo, error) {
	r := wire.NewReader(b)
	id := r.U64()
	v := netload.WebSocketInfo{URL: r.Str(maxURL), Protocol: r.Str(1024), Extensions: r.Str(8192)}
	if r.Done() != nil || id == 0 {
		return 0, v, ErrBad
	}
	return id, v, nil
}

type WebSocketChunk struct {
	ID      uint64
	Type    byte
	Final   bool
	Payload []byte
	Code    int
	Reason  string
}

func (q WebSocketChunk) Encode() []byte {
	var w wire.Writer
	w.U64(q.ID)
	w.U8(q.Type)
	w.Bool(q.Final)
	w.Bytes(q.Payload)
	w.U16(uint16(q.Code))
	w.Str(q.Reason)
	return w.Out()
}
func DecodeWebSocketChunk(b []byte) (WebSocketChunk, error) {
	r := wire.NewReader(b)
	q := WebSocketChunk{ID: r.U64(), Type: r.U8(), Final: r.Bool(), Payload: r.Bytes(WSChunkSize), Code: int(r.U16()), Reason: r.Str(123)}
	if r.Done() != nil || q.ID == 0 || q.Type != 1 && q.Type != 2 && q.Type != 8 || !utf8.ValidString(q.Reason) || q.Type == 8 && (!q.Final || len(q.Payload) != 0 || q.Code != 1005 && q.Code != 1000 && (q.Code < 3000 || q.Code > 4999)) || q.Type != 8 && (q.Code != 0 || q.Reason != "") {
		return q, ErrBad
	}
	return q, nil
}

// Stream records have a fixed-size header. Payload growth follows received
// chunks; no announced length causes an immediate large allocation.
func WriteWebSocketMessage(w io.Writer, v netload.WebSocketMessage) error {
	if len(v.Payload) > netload.WebSocketMaxMessage || len(v.Reason) > 123 {
		return ErrBad
	}
	var h [9]byte
	h[0] = v.Type
	if v.Clean {
		h[1] = 1
	}
	if v.Failed {
		h[1] |= 2
	}
	binary.LittleEndian.PutUint16(h[2:], uint16(v.Code))
	binary.LittleEndian.PutUint32(h[4:], uint32(len(v.Payload)))
	h[8] = byte(len(v.Reason))
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	if _, err := io.WriteString(w, v.Reason); err != nil {
		return err
	}
	_, err := w.Write(v.Payload)
	return err
}
func ReadWebSocketMessage(r io.Reader) (netload.WebSocketMessage, error) {
	return ReadWebSocketMessageBudget(r, nil)
}
func ReadWebSocketMessageBudget(r io.Reader, reserve func(int64) bool) (netload.WebSocketMessage, error) {
	var h [9]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return netload.WebSocketMessage{}, err
	}
	v := netload.WebSocketMessage{Type: h[0], Clean: h[1]&1 != 0, Failed: h[1]&2 != 0, Code: int(binary.LittleEndian.Uint16(h[2:]))}
	length := binary.LittleEndian.Uint32(h[4:])
	if length > netload.WebSocketMaxMessage {
		return v, ErrBad
	}
	n := int(length)
	reason := int(h[8])
	if h[1] > 3 || n > netload.WebSocketMaxMessage || reason > 123 || v.Type != 1 && v.Type != 2 && v.Type != 8 || v.Type == 8 && n != 0 || v.Type != 8 && (reason != 0 || v.Code != 0 || v.Clean || v.Failed) {
		return v, ErrBad
	}
	b := make([]byte, reason)
	if _, err := io.ReadFull(r, b); err != nil {
		return v, err
	}
	v.Reason = string(b)
	if !utf8.ValidString(v.Reason) {
		return v, ErrBad
	}
	for left := n; left > 0; {
		k := min(left, WSChunkSize)
		off := len(v.Payload)
		if off+k > cap(v.Payload) {
			capacity := min(n, max(off+k, 2*cap(v.Payload)))
			if reserve != nil && !reserve(int64(capacity)) {
				return v, ErrBad
			}
			next := make([]byte, off, capacity)
			copy(next, v.Payload)
			if reserve != nil && cap(v.Payload) > 0 {
				reserve(-int64(cap(v.Payload)))
			}
			v.Payload = next
		}
		v.Payload = v.Payload[:off+k]
		if _, err := io.ReadFull(r, v.Payload[off:]); err != nil {
			return v, err
		}
		left -= k
	}
	if v.Type == 1 && !utf8.Valid(v.Payload) {
		return v, ErrBad
	}
	return v, nil
}
