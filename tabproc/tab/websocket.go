package tab

import (
	"browser/netload"
	"browser/tabproc/proto"
	"context"
	"encoding/binary"
	"io"
	"sync"
)

func (n *remote) DialWebSocketMessages(ctx context.Context, q netload.WebSocketRequest) (netload.WebSocketMessages, error) {
	if q.URL == nil {
		return nil, proto.ErrBad
	}
	ctx, cancel := context.WithCancel(ctx)
	_, body, err := n.t.mux.CallStream(ctx, proto.KWebSocket, proto.WebSocketOpen{Client: netload.ClientFrom(ctx), URL: q.URL.String(), Protocols: q.Protocols}.Encode())
	if err != nil {
		cancel()
		return nil, err
	}
	if body == nil {
		cancel()
		return nil, proto.ErrBad
	}
	var h [4]byte
	_, err = io.ReadFull(body, h[:])
	size := binary.LittleEndian.Uint32(h[:])
	if err != nil || size > proto.MaxHeadBytes {
		body.Close()
		cancel()
		return nil, proto.ErrBad
	}
	b := make([]byte, size)
	if _, err = io.ReadFull(body, b); err != nil {
		body.Close()
		cancel()
		return nil, err
	}
	id, info, err := proto.DecodeWebSocketInfo(b)
	if err != nil {
		body.Close()
		cancel()
		return nil, err
	}
	return &remoteSocket{n: n, ctx: ctx, cancel: cancel, body: body, id: id, info: info}, nil
}

type remoteSocket struct {
	n      *remote
	ctx    context.Context
	cancel context.CancelFunc
	body   io.ReadCloser
	id     uint64
	info   netload.WebSocketInfo
	mu     sync.Mutex
}

func (s *remoteSocket) Info() netload.WebSocketInfo { return s.info }
func (s *remoteSocket) Close() error                { s.cancel(); return s.body.Close() }
func (s *remoteSocket) Receive(reserve func(int64) bool) (netload.WebSocketMessage, error) {
	return proto.ReadWebSocketMessageBudget(s.body, reserve)
}
func (s *remoteSocket) Send(v netload.WebSocketMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(v.Payload) > netload.WebSocketMaxMessage {
		return proto.ErrBad
	}
	for off := 0; ; {
		k := min(len(v.Payload)-off, proto.WSChunkSize)
		final := off+k == len(v.Payload)
		q := proto.WebSocketChunk{ID: s.id, Type: v.Type, Final: final, Payload: v.Payload[off : off+k], Code: v.Code, Reason: v.Reason}
		if _, err := s.n.t.mux.Call(s.ctx, proto.KWebSocketSend, q.Encode()); err != nil {
			return err
		}
		off += k
		if final {
			return nil
		}
	}
}
