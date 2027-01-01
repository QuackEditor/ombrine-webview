package tab

import (
	"browser/tabproc/proto"
)

// pushHistory sends the tab's current session history to the browser as a
// bounded KHistory notify, so the browser's back/forward menu and session
// file see it without asking (the menu opens while the tab is busy). The
// browser keeps only web entries of origins the tab committed.
func (t *tab) pushHistory() {
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p == nil {
		return
	}
	// the loop's published snapshot, without posting another loop task
	// (a posted SessionHistory task raced a reload's draft)
	es, cur := p.SessionHistoryNow()
	rs := proto.Restore{Current: cur}
	for _, e := range es {
		rs.Entries = append(rs.Entries, proto.RestoreEntry{URL: e.URL, Title: e.Title, Post: e.Post})
	}
	if b := rs.Encode(); b != nil {
		t.mux.Notify(proto.KHistory, b)
	}
}
