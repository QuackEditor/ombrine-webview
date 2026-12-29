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
// it), up to maxSearchFetches, one at a time (a new one replaces it),
// and after the user's history step back to one (searchHistory). The terms may change
// there (the page's search box): any page may already send its tab to
// DuckDuckGo with terms of its choosing, so they give a tab nothing
// more; the endpoint and the request are the browser's.

const (
	maxSearchFetches    = 30
	searchTimeout       = 30 * time.Second
	searchHistoryWindow = 15 * time.Second // as broker.Net.GrantHistory
)

type searchState struct {
	mu       sync.Mutex
	doc      broker.DocID // the about:search document the grant is for
	left     int
	ever     bool      // a search page was committed in this tab
	histTill time.Time // the user's history step may return to one
	histNav  uint64    // while no navigation began since (broker.Net.NavGen)
	gen      uint64    // of the request in flight
	cancel   context.CancelFunc
	running  int // requests still answering (at most maxSearchRunning)
}

// maxSearchRunning bounds the requests a tab keeps answering: one
// replaced (its stream may wait for credit a tab does not return) and
// one new.
const maxSearchRunning = 2

// grantSearch allows about:search's requests to the local document
// doc (0: none, another page), and ends one in flight.
func (t *Tab) grantSearch(doc broker.DocID) {
	t.search.mu.Lock()
	t.search.doc, t.search.left = doc, maxSearchFetches
	if doc != 0 {
		t.search.ever = true
	}
	t.search.endLocked()
	t.search.mu.Unlock()
}

// endLocked cancels the request in flight; s.mu is held.
func (s *searchState) endLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.gen++
}

// searchHistory notes the user's back, forward or reload: within
// searchHistoryWindow, a search page of this tab's history may fetch
// again (the tab's engine returns to it without the browser's
// Navigate). It gets a new local record, as Navigate gives one.
func (t *Tab) searchHistory() {
	gen := t.net.NavGen()
	t.search.mu.Lock()
	if t.search.ever {
		t.search.histTill, t.search.histNav = time.Now().Add(searchHistoryWindow), gen
	}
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
	granted := ok && t.search.doc != 0 && top.ID == t.search.doc
	step := !granted && t.search.ever && time.Now().Before(t.search.histTill)
	histNav := t.search.histNav
	if step {
		t.search.histTill = time.Time{} // one step, one page
	}
	t.search.mu.Unlock()
	if step {
		// A history step back to a search page: a new local record
		// for it, unless a navigation began since the user's step. The
		// tab takes it as its top-level record (a notification: it
		// arrives whatever becomes of this request).
		local, err := t.net.CommitLocalAt(histNav)
		if err != nil {
			r.Error("search not allowed")
			return nil
		}
		t.grantSearch(local)
		var w wire.Writer
		w.U64(uint64(local))
		t.mux.Notify(proto.KSearchLocal, w.Out())
		top, ok = t.net.Docs.Top()
	}
	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	t.search.mu.Lock()
	allowed := ok && t.search.doc != 0 && top.ID == t.search.doc && t.search.left > 0 && t.search.running < maxSearchRunning
	var gen uint64
	if allowed {
		// A new request replaces the one in flight (a new search from
		// the page, a reload): one at a time.
		t.search.left--
		t.search.endLocked()
		t.search.cancel, gen = cancel, t.search.gen
		t.search.running++
	}
	t.search.mu.Unlock()
	if !allowed {
		cancel()
		r.Error("search not allowed")
		return nil
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		t.searchDone(gen)
		cancel()
		r.Error("too many requests at once")
		return nil
	}
	go func() {
		defer t.searchDone(gen)
		defer cancel()
		go func() {
			select {
			case <-r.Canceled():
				cancel()
			case <-ctx.Done():
			}
		}()
		if q.Q == "" {
			// The page without results: nothing to fetch.
			if _, err := s.Write(proto.SearchHead{Status: 204}.Encode()); err == nil {
				s.Close(nil)
			}
			return
		}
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

// searchDone ends request gen, unless another replaced it.
func (t *Tab) searchDone(gen uint64) {
	t.search.mu.Lock()
	if t.search.gen == gen {
		t.search.cancel = nil
	}
	t.search.running--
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
	// No redirects: the request never leaves the fixed endpoint (a
	// redirect would take the profile's cookies elsewhere and hand the
	// tab another site's response).
	resp, err := t.net.Loader.Fetch(ctx, netload.Request{URL: u, Dest: netload.DestDocument, MaxBodySize: proto.MaxSearchBody, Redirect: netload.RedirectError})
	if err != nil {
		return nil, err
	}
	if resp.Status < 100 || resp.Status > 599 {
		return nil, errors.New("host: bad status")
	}
	return resp, nil
}
