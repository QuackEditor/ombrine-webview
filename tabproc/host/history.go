package host

import (
	"net/url"
	"time"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
)

// A committed top-level document may update the history title for its
// URL. Reloads and history loads can update an existing visit's title.
type historyState struct {
	doc   broker.DocID
	url   string // the committed history URL
	title string // its title as recorded
}

func (t *Tab) recordHistoryCommit(id broker.DocID, requested, final *url.URL, addVisit bool) {
	if t.o.Profile == nil || t.o.Widget != "" || final == nil {
		return
	}
	switch final.Scheme {
	case "http", "https", "file":
	default:
		return
	}
	u := final.String()
	t.histMu.Lock()
	defer t.histMu.Unlock()
	if addVisit {
		src := ""
		if requested != nil && (requested.Scheme == "http" || requested.Scheme == "https") {
			f := *requested
			f.Fragment, f.RawFragment = "", ""
			if f.Path == "" && f.Host != "" {
				f.Path = "/"
			}
			src = f.String()
		}
		t.o.Profile.History().AddRedirected(src, u, "", time.Now())
	}
	t.hist = historyState{doc: id, url: u}
}

// historyTitle records the title of the visited document (KState).
func (t *Tab) historyTitle(st proto.State) {
	if t.o.Profile == nil || st.HistoryClient == 0 || st.Title == "" {
		return
	}
	t.histMu.Lock()
	defer t.histMu.Unlock()
	h := &t.hist
	if h.doc != broker.DocID(st.HistoryClient) || st.Title == h.title {
		return
	}
	top, ok := t.net.Docs.Top()
	if !ok || top.ID != h.doc {
		return
	}
	h.title = st.Title
	t.o.Profile.History().SetTitle(h.url, st.Title)
}
