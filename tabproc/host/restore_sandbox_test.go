package host

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// A restored session history in a tab process: the current entry loads
// as the browser's navigation, back and forward offer the others.
func TestTabRestoreHistory(t *testing.T) {
	skipUnavailable(t)
	refs := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a" {
			refs <- r.Header.Get("Referer") + "|" + r.Header.Get("Sec-Fetch-Site")
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>page " + strings.TrimPrefix(r.URL.Path, "/") + "</title>"))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	es := []proto.RestoreEntry{{URL: srv.URL + "/a", Title: "a"}, {URL: "about:settings"}, {URL: srv.URL + "/b", Title: "b"}, {URL: srv.URL + "/c", Title: "c"}}
	if err := tab.RestoreHistory(es, 2, 0, 0); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the restored page", func(s proto.State, _ *image.RGBA) bool {
		return s.Title == "page b" && s.CanBack && s.CanForward
	})
	tab.Command(proto.Command{Op: proto.CmdBack})
	w.until(t, "the entry before", func(s proto.State, _ *image.RGBA) bool { return s.Title == "page a" })
	// a history step, as in one process: not with page b's authority
	if got := <-refs; got != "|none" {
		t.Fatalf("back to a restored entry went as %q (Referer|Sec-Fetch-Site)", got)
	}
	// an internal page or a non-web URL is not restored in the tab
	if err := tab.RestoreHistory([]proto.RestoreEntry{{URL: "about:settings"}}, 0, 0, 0); err == nil {
		t.Fatal("restored an internal page in the tab")
	}
}

// The tab's session history reaches the browser (session file,
// back/forward menu), web entries only.
func TestTabSessionHistory(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>page " + strings.TrimPrefix(r.URL.Path, "/") + "</title>"))
	}))
	defer srv.Close()
	w := newWatcher()
	pushed := make(chan struct{}, 1)
	tab, err := Start(Options{W: 100, H: 100, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnSessionHistory: func(es []proto.RestoreEntry, cur int) {
			if len(es) == 3 && cur == 2 && es[cur].Title == "page c" {
				select {
				case pushed <- struct{}{}:
				default:
				}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	for _, p := range []string{"a", "b", "c"} {
		if err := tab.Navigate(srv.URL + "/" + p); err != nil {
			t.Fatal(err)
		}
		w.until(t, "page "+p, func(s proto.State, _ *image.RGBA) bool { return s.Title == "page "+p })
	}
	select {
	case <-pushed:
	case <-time.After(5 * time.Second):
		t.Fatal("missing pushed history after navigation with unchanged back/forward state")
	}
	es, cur, ok := tab.SessionHistory(context.Background())
	if !ok || len(es) != 3 || cur != 2 || es[0].URL != srv.URL+"/a" || es[1].Title != "page b" {
		t.Fatalf("history %+v current %d ok %v", es, cur, ok)
	}
}
