package host

import (
	"net/url"
	"strings"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

// RestoreHistory restores a session history in the tab (session restore,
// reopening a closed tab): entries oldest first, current loaded as the
// browser's navigation (a token for its URL, as Navigate), the others
// offered by back and forward. Only web pages (http, https): the caller
// navigates to anything else itself.

// maxVisited is broker.maxVisited: the restored URLs a history step may
// go to without the page's authority (the nearest to the current one).
const maxVisited = 64
func (t *Tab) RestoreHistory(entries []proto.RestoreEntry, current int, scrollX, scrollY float64) error {
	if t.o.Widget != "" || current < 0 || current >= len(entries) {
		return broker.ErrDenied
	}
	es := make([]proto.RestoreEntry, 0, len(entries))
	var us []*url.URL
	cur := -1
	for i, e := range entries {
		u, err := netload.ParseURL(e.URL)
		if err != nil || u == nil || u.User != nil || !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
			if i == current {
				return broker.ErrDenied
			}
			continue
		}
		if i == current {
			cur = len(es)
		}
		es = append(es, proto.RestoreEntry{URL: u.String(), Title: e.Title})
		us = append(us, u)
	}
	cu, _ := netload.ParseURL(es[cur].URL)
	tok := t.net.IssueNavToken(cu)
	if tok == 0 {
		return broker.ErrDenied
	}
	b := proto.Restore{Entries: es, Current: cur, Token: tok, ScrollX: scrollX, ScrollY: scrollY}.Encode()
	if b == nil {
		return broker.ErrDenied
	}
	if len(us) > maxVisited {
		lo := min(max(0, cur-maxVisited/2), len(us)-maxVisited)
		us = us[lo : lo+maxVisited]
	}
	t.net.Restored(us)
	return t.mux.Notify(proto.KRestore, b)
}
