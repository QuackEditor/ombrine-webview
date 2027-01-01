package host

import (
	"net/url"
	"time"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

// Browsing history for tabs in a process: the broker reports each
// top-level visit (broker.Net.OnVisit: not source views, history steps
// or reloads) and the browser records it in the tab's profile, as the
// engine does in one process (engine recordVisit). The title follows the
// tab's state for the visited URL (engine: History.SetTitle on the
// document's title); the tab names its own document's title, as a page
// does in one process.

type historyState struct {
	doc   broker.DocID
	url   string // the URL of the last recorded visit ("" none)
	title string // its title as recorded
}

// recordVisit adds a visit to the profile's history (broker OnVisit).
func (t *Tab) recordVisit(id broker.DocID, requested, final *url.URL) {
	if t.o.Profile == nil || t.o.Widget != "" || final == nil {
		return
	}
	switch final.Scheme {
	case "http", "https", "file":
	default:
		return
	}
	src := ""
	if requested != nil && (requested.Scheme == "http" || requested.Scheme == "https") {
		f := *requested
		f.Fragment, f.RawFragment = "", ""
		if f.Path == "" && f.Host != "" {
			f.Path = "/"
		}
		src = f.String()
	}
	u := final.String()
	t.histMu.Lock()
	t.o.Profile.History().AddRedirected(src, u, "", time.Now())
	t.hist = historyState{doc: id, url: u}
	t.histMu.Unlock()
}

// historyTitle records the title of the visited document (KState).
func (t *Tab) historyTitle(st proto.State) {
	if t.o.Profile == nil || st.Title == "" || t.net.LastFailure().Req != nil {
		return
	}
	t.histMu.Lock()
	defer t.histMu.Unlock()
	h := &t.hist
	if h.doc == 0 || noFragment(st.URL) != noFragment(h.url) || st.Title == h.title {
		return
	}
	top, ok := t.net.Docs.Top()
	if !ok || top.ID != h.doc {
		return
	}
	h.title = st.Title
	t.o.Profile.History().SetTitle(h.url, st.Title)
}

func noFragment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' {
			return s[:i]
		}
	}
	return s
}
