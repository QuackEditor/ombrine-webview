package host

import (
	"browser/contentblock"
	"context"
	"encoding/binary"
	"sync"
	"sync/atomic"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webapi"
)

// wsHostBudget bounds what a tab's sockets make the browser hold (message
// assembly, sends, receives not yet taken by the tab), below the page
// budget the engine allows a page: a maximum incompressible message
// with deflate peaks near four (the payload, then the compressor's
// buffer growing by doubling), with room for receives.
const wsHostBudget = 5 * netload.WebSocketMaxMessage

type webSockets struct {
	mu   sync.Mutex
	open map[uint64]*hostSocket
	dial webapi.WebSocketMessageDialer
}
type hostSocket struct {
	mu      sync.Mutex
	conn    netload.WebSocketMessages
	data    []byte
	typ     byte
	release []func()
	closed  bool
	doc     broker.DocID // the document it was opened for
	// sending: a chunk is being taken (the tab sends one at a time); the
	// network write runs off the mux's one worker.
	sending atomic.Bool
}

func (t *Tab) webSocket(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeWebSocketOpen(m.Payload)
	if err != nil || m.ID == 0 {
		r.Error("invalid WebSocket request")
		return
	}
	releaseSlot, ok := t.net.AcquireWebSocket()
	if !ok {
		r.Error("WebSocket limit")
		return
	}
	t.ws.mu.Lock()
	if t.ws.open == nil {
		t.ws.open = make(map[uint64]*hostSocket)
		t.ws.dial.Limit = wsHostBudget // before the dialer's first use
	}
	if len(t.ws.open) >= 64 {
		t.ws.mu.Unlock()
		releaseSlot()
		r.Error("WebSocket limit")
		return
	}
	hs := &hostSocket{doc: broker.DocID(q.Client)}
	t.ws.open[m.ID] = hs
	t.ws.mu.Unlock()
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		t.ws.mu.Lock()
		delete(t.ws.open, m.ID)
		t.ws.mu.Unlock()
		releaseSlot()
		r.Error("stream limit")
		return
	}
	go func() {
		defer releaseSlot()
		defer func() {
			t.ws.mu.Lock()
			delete(t.ws.open, m.ID)
			t.ws.mu.Unlock()
			hs.mu.Lock()
			hs.closed = true
			for _, f := range hs.release {
				f()
			}
			hs.release = nil
			hs.data = nil
			hs.mu.Unlock()
		}()
		ctx, cancel := t.net.WatchDocument(context.Background(), broker.DocID(q.Client))
		defer cancel()
		// Judged and counted on this tab's page, as its fetches are (else
		// the blocker takes the newest page of the same URL, any tab's).
		if d, ok := t.net.Docs.Get(broker.DocID(q.Client)); ok && d.BlockPage != nil {
			ctx = contentblock.WithPage(ctx, d.BlockPage)
		}
		stopStream := context.AfterFunc(ctx, func() { wire.AbortStream(s, ctx.Err()) })
		defer stopStream()
		go func() {
			select {
			case <-r.Canceled():
				cancel()
			case <-t.proc.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
		req, err := t.net.WebSocketRequest(broker.DocID(q.Client), q.URL, q.Protocols)
		if err != nil {
			s.Close(err)
			return
		}
		conn, err := t.ws.dial.Dial(ctx, t.net.Loader, req)
		// The lifetime context must outlive the handshake timeout.
		if err != nil {
			s.Close(err)
			return
		}
		defer conn.Close()
		hs.mu.Lock()
		hs.conn = conn
		hs.mu.Unlock()
		head := proto.EncodeWebSocketInfo(m.ID, conn.Info())
		if _, err = s.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(head)))); err != nil {
			return
		}
		if _, err = s.Write(head); err != nil {
			return
		}
		for {
			v, err := conn.Receive(nil)
			if err != nil {
				s.Close(err)
				return
			}
			err = proto.WriteWebSocketMessage(s, v)
			if v.Release != nil {
				v.Release()
			}
			if err != nil {
				return
			}
			if v.Type == 8 {
				s.Close(nil)
				return
			}
		}
	}()
}
func (t *Tab) webSocketSend(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeWebSocketChunk(m.Payload)
	if err != nil || m.ID == 0 {
		r.Error("invalid WebSocket message")
		return
	}
	t.ws.mu.Lock()
	hs := t.ws.open[q.ID]
	t.ws.mu.Unlock()
	if hs == nil {
		r.Error("unknown WebSocket")
		return
	}
	if _, ok := t.net.Docs.Get(hs.doc); !ok {
		// Revoked: on this worker, after the revocation (a frame gone, a
		// new page) the tab sent ahead of this chunk; the socket closes.
		r.Error("WebSocket document gone")
		return
	}
	if !hs.sending.CompareAndSwap(false, true) {
		// A tab sends a socket's chunks one at a time, each answered.
		// (Not hs.mu: the send in progress may hold it in a network
		// write, and this runs on the mux's one worker.)
		r.Error("WebSocket send in progress")
		return
	}
	go t.webSocketTake(hs, q, sendDone{r, func() { hs.sending.Store(false) }})
}

// webSocketTake adds a chunk to its message and sends a complete one.
func (t *Tab) webSocketTake(hs *hostSocket, q proto.WebSocketChunk, r wire.Responder) {
	var err error
	hs.mu.Lock()
	defer hs.mu.Unlock()
	fail := func() {
		if hs.conn != nil {
			hs.conn.Close()
		}
		r.Error("invalid WebSocket state")
	}
	if hs.closed || hs.conn == nil || hs.typ != 0 && hs.typ != q.Type || len(q.Payload) > netload.WebSocketMaxMessage-len(hs.data) || q.Type == 8 && hs.typ != 0 {
		fail()
		return
	}
	if len(hs.release) >= 4096 {
		fail()
		return
	}
	capacity := cap(hs.data)
	if len(hs.data)+len(q.Payload) > capacity {
		capacity = min(netload.WebSocketMaxMessage, max(len(hs.data)+len(q.Payload), 2*capacity))
	}
	release, ok := t.ws.dial.Reserve(int64(capacity-cap(hs.data)) + 64)
	if !ok {
		fail()
		return
	}
	hs.release = append(hs.release, release)
	hs.typ = q.Type
	if capacity > cap(hs.data) {
		temporary, ok := t.ws.dial.Reserve(int64(cap(hs.data)))
		if !ok {
			fail()
			return
		}
		next := make([]byte, len(hs.data), capacity)
		copy(next, hs.data)
		hs.data = next
		temporary()
	}
	hs.data = append(hs.data, q.Payload...)
	if q.Final {
		// Send charges the payload itself: the assembly's charge goes
		// first, not to count the message twice.
		for _, f := range hs.release {
			f()
		}
		data := hs.data
		hs.release, hs.data, hs.typ = nil, nil, 0
		err = hs.conn.Send(netload.WebSocketMessage{Type: q.Type, Payload: data, Code: q.Code, Reason: q.Reason})
		if err != nil {
			fail()
			return
		}
	}
	r.Reply(proto.KWebSocketSend, nil)
}

// sendDone ends a socket's send in progress before its answer goes out:
// the tab sends the next chunk as soon as it has the answer.
type sendDone struct {
	wire.Responder
	done func()
}

func (r sendDone) Reply(k wire.Kind, b []byte) error { r.done(); return r.Responder.Reply(k, b) }
func (r sendDone) Error(s string) error              { r.done(); return r.Responder.Error(s) }
