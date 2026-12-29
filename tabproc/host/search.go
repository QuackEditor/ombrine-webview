package host

import (
	"context"
	"errors"
	"sync"
	"time"

	"browser/internal/ddgsearch"
	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// about:search in a tab process: the tab builds the results page (it
// parses the search engine's HTML, which never reaches the browser's
// own parser), the browser makes the request. Only while the tab shows
// an about:search page the browser committed (Navigate grants it to
// that local document; the page's own links and search box stay in
// it), up to maxSearchFetches, one at a time. The terms may change
// there (the page's search box): any page may already send its tab to
// DuckDuckGo with terms of its choosing, so they give a tab nothing
// more; the endpoint and the request are the browser's.

const (
	maxSearchFetches = 30
	searchTimeout    = 30 * time.Second
)

type searchState struct {
	mu   sync.Mutex
	doc  broker.DocID // the about:search document the grant is for
	left int
	busy bool
}

// grantSearch allows about:search's requests to the local document
// doc (0: none, another page).
func (t *Tab) grantSearch(doc broker.DocID) {
	t.search.mu.Lock()
	t.search.doc, t.search.left = doc, maxSearchFetches
	t.search.mu.Unlock()
}

// searchMsg handles a KSearch: a stream call.
func (t *Tab) searchMsg(m wire.Msg, r wire.Responder) error {
	if m.ID == 0 {
		return errors.New("host: search as a notification")
	}
	q, err := proto.DecodeSearchReq(m.Payload)
	if err != nil {
		return err
	}
	top, ok := t.net.Docs.Top()
	t.search.mu.Lock()
	allowed := ok && top.ID == t.search.doc && t.search.doc != 0 && t.search.left > 0 && !t.search.busy
	if allowed {
		t.search.left--
		t.search.busy = true
	}
	t.search.mu.Unlock()
	if !allowed {
		r.Error("search not allowed")
		return nil
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		t.searchDone()
		r.Error("too many requests at once")
		return nil
	}
	go func() {
		defer t.searchDone()
		ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
		defer cancel()
		go func() {
			select {
			case <-r.Canceled():
				cancel()
			case <-ctx.Done():
			}
		}()
		resp, err := t.fetchSearch(ctx, q)
		if err != nil {
			s.Close(err)
			return
		}
		if len(resp.Body) > proto.MaxSearchBody {
			s.Close(errors.New("host: search results too large"))
			return
		}
		if _, err := s.Write(proto.SearchHead{Status: uint16(resp.Status), ContentType: resp.ContentTypeHeader()}.Encode()); err != nil {
			return
		}
		if len(resp.Body) > 0 {
			if _, err := s.Write(resp.Body); err != nil {
				return
			}
		}
		s.Close(nil)
	}()
	return nil
}

// OnSearchPage reports whether the tab shows the about:search page the
// browser committed (the address bar may show its terms).
func (t *Tab) OnSearchPage() bool {
	top, ok := t.net.Docs.Top()
	t.search.mu.Lock()
	defer t.search.mu.Unlock()
	return ok && t.search.doc != 0 && top.ID == t.search.doc
}

func (t *Tab) searchDone() {
	t.search.mu.Lock()
	t.search.busy = false
	t.search.mu.Unlock()
}

// fetchSearch makes the search request, as the engine does in the
// browser process (the profile's loader; a top-level request of the
// browser's own).
func (t *Tab) fetchSearch(ctx context.Context, q proto.SearchReq) (*netload.Response, error) {
	if t.net.Loader == nil {
		return nil, errors.New("host: no network")
	}
	ep := t.o.SearchEndpoint
	if ep == "" {
		ep = ddgsearch.Endpoint
	}
	u, err := ddgsearch.RequestURL(ep, q.Q, q.Offset)
	if err != nil {
		return nil, err
	}
	resp, err := t.net.Loader.Fetch(ctx, netload.Request{URL: u, Dest: netload.DestDocument, MaxBodySize: proto.MaxSearchBody})
	if err != nil {
		return nil, err
	}
	if resp.Status < 100 || resp.Status > 599 {
		return nil, errors.New("host: bad status")
	}
	return resp, nil
}
