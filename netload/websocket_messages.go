package netload

import "context"

// RemoteWebSocket is the optional message transport of a remote loader.
// Implementations retain all framing and network authority in the browser.
type RemoteWebSocket interface {
	DialWebSocketMessages(context.Context, WebSocketRequest) (WebSocketMessages, error)
}

// WebSocketMaxMessage bounds each message in the IPC protocol and RFC reader.
const WebSocketMaxMessage = 64 << 20

type WebSocketInfo struct{ URL, Protocol, Extensions string }
type WebSocketMessage struct {
	Type    byte // 1 text, 2 binary, 8 close
	Payload []byte
	Code    int // 1005 denotes a close without a status
	Reason  string
	Clean   bool
	Failed  bool
	// Release relinquishes a browser-side receive budget reservation.
	Release func()
}
type WebSocketMessages interface {
	Info() WebSocketInfo
	Send(WebSocketMessage) error
	// Receive charges allocations through reserve before growing payloads.
	// A negative charge releases the old allocation after a copy. Browser
	// endpoints use their own ledger and accept nil. Call Release after use.
	Receive(reserve func(int64) bool) (WebSocketMessage, error)
	Close() error
}
