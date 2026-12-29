package tab

import (
	"context"
	"errors"
	"io"
	"net/http"

	"browser/netload"
	"browser/tabproc/proto"
)

// searchFetch asks the browser for about:search's results
// (engine.Config.SearchFetch): the tab has no network; the page is
// built here from the response (host/search.go).
func (t *tab) searchFetch(ctx context.Context, q, offset string) (*netload.Response, error) {
	_, body, err := t.mux.CallStream(ctx, proto.KSearch, proto.SearchReq{Q: q, Offset: offset}.Encode())
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errors.New("tab: no search results")
	}
	defer body.Close()
	var hb [proto.SearchHeadLen]byte
	if _, err := io.ReadFull(body, hb[:]); err != nil {
		return nil, err
	}
	h, n, err := proto.DecodeSearchHead(hb)
	if err != nil {
		return nil, err
	}
	if h.Local != 0 {
		// The browser's new record for a search page a history step
		// returned to: this document's requests go with it.
		t.mu.Lock()
		t.top, t.topLocal = h.Local, true
		t.mu.Unlock()
	}
	status := h.Status
	ct := make([]byte, n)
	if _, err := io.ReadFull(body, ct); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(body, proto.MaxSearchBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > proto.MaxSearchBody {
		return nil, errors.New("tab: search results too large")
	}
	return &netload.Response{Status: int(status), Header: http.Header{"Content-Type": {string(ct)}}, Body: b}, nil
}
