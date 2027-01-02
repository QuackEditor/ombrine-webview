package tab

import (
	"context"
	"errors"
	"sync/atomic"

	"browser/tabproc/proto"
)

var uploadIDs atomic.Uint64

// errBodyTooLarge: over the browser's limit for a request body.
var errBodyTooLarge = errors.New("tab: request body too large")

// sendBody sends a request body too large for the request message ahead
// to the browser, in pieces (proto.Upload), and returns its ID.
func (t *tab) sendBody(ctx context.Context, body []byte) (uint64, error) {
	if len(body) > 8<<20 { // broker.Build's limit
		return 0, errBodyTooLarge
	}
	id := uploadIDs.Add(1)
	for off := 0; ; {
		end := min(off+proto.MaxUploadPiece, len(body))
		m := proto.Upload{ID: id, Data: body[off:end], Last: end == len(body)}
		if _, err := t.mux.Call(ctx, proto.KUpload, m.Encode()); err != nil {
			return 0, err
		}
		if m.Last {
			return id, nil
		}
		off = end
	}
}
