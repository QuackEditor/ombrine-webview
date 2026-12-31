package webapi

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"sync"
	"time"
	"unicode/utf8"

	"browser/netload"
)

// WebSocketMessageDialer shares the existing RFC 6455/7692 implementation
// and one byte/work ledger across every socket belonging to a tab.
type WebSocketMessageDialer struct {
	// Limit, if set before the first use, replaces the page budget
	// (netBudgetBytes) for the ledger.
	Limit int64
	once  sync.Once
	nb    *netBudget
}

func (d *WebSocketMessageDialer) budget() {
	d.once.Do(func() {
		d.nb = newNetBudget()
		if d.Limit > 0 {
			d.nb.limit = d.Limit
		}
	})
}

func (d *WebSocketMessageDialer) Dial(ctx context.Context, ld *netload.Loader, req netload.WebSocketRequest) (netload.WebSocketMessages, error) {
	d.budget()
	key := netHostKey(req.URL)
	if !d.nb.wsAcquire(key) {
		return nil, errWSLimit
	}
	state := int64(0)
	if d.nb.tryCharge(wsCodecBytes) {
		state = wsCodecBytes
	} else {
		req.DisableCompression = true
	}
	setup, cancel := context.WithTimeout(ctx, wsConnectTimeout)
	sc, err := ld.DialWebSocket(setup, req)
	cancel()
	if err != nil {
		d.nb.uncharge(state)
		d.nb.wsRelease(key)
		return nil, err
	}
	if !sc.Deflate.Enabled {
		d.nb.uncharge(state)
		state = 0
	}
	c := newWSConn(d.nb, nil)
	c.conn = sc.Conn
	m := &messageSocket{c: c, info: netload.WebSocketInfo{URL: sc.URL.String(), Protocol: sc.Protocol, Extensions: sc.Extensions}, events: make(chan netload.WebSocketMessage, 1), done: make(chan struct{})}
	if sc.Deflate.Enabled {
		m.def = newWSDeflater(sc.Deflate)
		m.def.buf.nb = d.nb
	}
	stop := context.AfterFunc(ctx, c.abort)
	go func() {
		defer close(m.done)
		defer d.nb.wsRelease(key)
		defer stop()
		defer c.abort()
		writer := make(chan struct{})
		go func() { defer close(writer); c.writeLoop(sc.Conn, netload.WebSocketDeflate{}, nil) }()
		// The queue carries browser-originated pongs only.
		c.readMessages(sc.Conn, sc.Reader, sc.Deflate, func(b []byte, typ byte, ch *netCharge) {
			if len(b) > 0 {
				runtime.AddCleanup(&b[0], (*netCharge).release, ch)
			}
			ack := make(chan struct{})
			var once sync.Once
			release := func() { once.Do(func() { ch.release(); close(ack) }) }
			select {
			case m.events <- netload.WebSocketMessage{Type: typ, Payload: b, Release: release}:
			case <-c.stopped:
				release()
				return
			}
			select {
			case <-ack:
			case <-c.stopped:
				release()
			}
		}, func(clean bool, code int, reason string, failed bool) {
			select {
			case m.events <- netload.WebSocketMessage{Type: 8, Code: code, Reason: reason, Clean: clean, Failed: failed}:
			default:
			}
		})
		<-writer
		m.mu.Lock()
		if m.def != nil {
			m.def.buf.release()
		}
		d.nb.uncharge(state)
		m.mu.Unlock()
	}()
	return m, nil
}

type messageSocket struct {
	c      *wsConn
	info   netload.WebSocketInfo
	events chan netload.WebSocketMessage
	done   chan struct{}
	mu     sync.Mutex
	def    *wsDeflater
}

func (m *messageSocket) Info() netload.WebSocketInfo { return m.info }
func (m *messageSocket) Receive(_ func(int64) bool) (netload.WebSocketMessage, error) {
	select {
	case v := <-m.events:
		return v, nil
	default:
	}
	select {
	case v := <-m.events:
		return v, nil
	case <-m.done:
		select {
		case v := <-m.events:
			return v, nil
		default:
			return netload.WebSocketMessage{}, io.EOF
		}
	}
}
func (m *messageSocket) Close() error { m.c.abort(); return nil }
func (m *messageSocket) Send(v netload.WebSocketMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.c.mu.Lock()
	shutdown := m.c.shutdown
	m.c.mu.Unlock()
	if shutdown {
		return io.ErrClosedPipe
	}
	if len(v.Payload) > netload.WebSocketMaxMessage || v.Type != 1 && v.Type != 2 && v.Type != 8 || v.Type == 1 && !utf8.Valid(v.Payload) {
		return errors.New("invalid WebSocket message")
	}
	if v.Type == 8 {
		if v.Code != 1005 && v.Code != 1000 && (v.Code < 3000 || v.Code > 4999) || len(v.Reason) > 123 || !utf8.ValidString(v.Reason) {
			return errors.New("invalid WebSocket close")
		}
		var p []byte
		if v.Code != 1005 {
			p = binary.BigEndian.AppendUint16(p, uint16(v.Code))
			p = append(p, v.Reason...)
		}
		m.c.mu.Lock()
		m.c.closing = true
		if m.c.closeTimer == nil {
			m.c.closeTimer = time.AfterFunc(wsCloseTimeout, m.c.abort)
		}
		m.c.mu.Unlock()
		return m.c.writeFrame(m.c.conn, 8, false, p)
	}
	n := int64(len(v.Payload))
	if !m.c.nb.tryCharge(n) {
		return errNetBudget
	}
	defer m.c.nb.uncharge(n)
	b := v.Payload
	if m.def != nil {
		defer m.def.trimScratch()
		defer m.def.buf.release()
		var err error
		b, err = m.def.compress(b)
		if err != nil {
			return err
		}
	}
	return m.c.writeFrame(m.c.conn, v.Type, m.def != nil, b)
}

func (w *Window) wsRemote(ws *webSocket, c *wsConn, ctx context.Context, ld *netload.Loader, req netload.WebSocketRequest, fail func(string)) {
	if ld.InlineOnly {
		fail(netload.ErrInlineOnly.Error())
		return
	}
	r, ok := ld.Remote.(netload.RemoteWebSocket)
	if !ok {
		fail(netload.ErrRemoteUnsupported.Error())
		return
	}
	lifetime, cancel := context.WithCancel(w.ctx)
	defer cancel()
	stopSetup := context.AfterFunc(ctx, cancel)
	m, err := r.DialWebSocketMessages(lifetime, req)
	stopSetup()
	if err != nil {
		fail(err.Error())
		return
	}
	defer m.Close()
	c.mu.Lock()
	if c.shutdown {
		c.mu.Unlock()
		return
	}
	c.remote = m
	c.mu.Unlock()
	info := m.Info()
	w.Post("websocket", func() {
		if ws.state != wsConnecting {
			c.abort()
			w.wsFinish(ws, false, 1006, "", false)
			return
		}
		ws.state = wsOpen
		ws.url = info.URL
		ws.protocol = info.Protocol
		ws.extensions = info.Extensions
		w.FireEvent(ws, "open", false, false)
	})
	writer := make(chan struct{})
	go func() {
		defer close(writer)
		for {
			c.mu.Lock()
			if c.shutdown {
				c.mu.Unlock()
				return
			}
			if c.head == nil {
				c.mu.Unlock()
				<-c.wake
				continue
			}
			f := c.popLocked()
			c.mu.Unlock()
			v := netload.WebSocketMessage{Type: f.op, Payload: f.payload}
			if f.op == 8 {
				v.Payload = nil
				v.Code = 1005
			}
			if f.op == 8 && len(f.payload) >= 2 {
				v.Code = int(binary.BigEndian.Uint16(f.payload))
				v.Reason = string(f.payload[2:])
			}
			err := m.Send(v)
			if f.op < 8 {
				n := int64(len(f.payload))
				c.mu.Lock()
				if !c.shutdown {
					c.queued -= len(f.payload)
					c.outstanding--
				}
				c.mu.Unlock()
				c.nb.uncharge(n + wsFrameCharge)
				if err == nil {
					w.Post("websocket", func() { ws.buffered -= n })
				}
			}
			if err != nil {
				c.abort()
				return
			}
		}
	}()
	defer func() { c.abort(); <-writer }()
	for c.waitDrained() {
		held := int64(0)
		v, err := m.Receive(func(n int64) bool {
			if n < 0 {
				c.nb.uncharge(-n)
				held += n
				return true
			}
			if !c.nb.waitCharge(n, wsBudgetWait, c.stopped) {
				return false
			}
			held += n
			return true
		})
		if err != nil {
			c.nb.uncharge(held)
			w.Post("websocket", func() { w.wsFinish(ws, false, 1006, "", true) })
			return
		}
		if v.Type == 8 {
			w.Post("websocket", func() { w.wsFinish(ws, v.Clean, v.Code, v.Reason, v.Failed) })
			return
		}
		w.wsDeliver(ws, c, v.Payload, v.Type, &netCharge{b: c.nb, n: held})
	}
}

// Reserve charges host-side message assembly to the same per-tab ledger.
func (d *WebSocketMessageDialer) Reserve(n int64) (func(), bool) {
	d.budget()
	if n < 0 || !d.nb.tryCharge(n) {
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { d.nb.uncharge(n) }) }, true
}
