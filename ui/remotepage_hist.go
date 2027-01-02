package ui

// The session history of a page in a tab process: the tab reports it,
// the browser keeps only web entries of origins the tab committed
// (tabproc/host SessionHistory), for the session file, reopening a
// closed tab and the back/forward menu.

import (
	"context"

	"browser/engine"
)

// SessionHistory asks the tab for its history and calls fn with it
// (from another goroutine); with current -1 if the tab could not answer
// (the caller keeps what it had: a restored history the tab has not
// loaded yet must not be lost).
func (p *remotePage) SessionHistory(fn func(entries []engine.SessionEntry, current int)) {
	t := p.current()
	if t == nil || p.isCrashed() {
		go fn(nil, -1)
		return
	}
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-p.closedCh():
				cancel()
			case <-ctx.Done():
			}
		}()
		rs, cur, ok := t.SessionHistory(ctx)
		if !ok {
			fn(nil, -1)
			return
		}
		es := make([]engine.SessionEntry, len(rs))
		for i, e := range rs {
			es[i] = engine.SessionEntry{URL: e.URL, Title: e.Title, Post: e.Post}
		}
		p.mu.Lock()
		p.hist, p.histCur = es, cur
		p.mu.Unlock()
		fn(es, cur)
	}()
}

// SessionHistoryNow is the history the tab last reported, at once (the
// back/forward menu opens while the tab is busy).
func (p *remotePage) SessionHistoryNow() (entries []engine.SessionEntry, current int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.hist) == 0 {
		return nil, -1
	}
	return append([]engine.SessionEntry(nil), p.hist...), p.histCur
}
