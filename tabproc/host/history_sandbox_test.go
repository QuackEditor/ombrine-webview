//go:build linux

package host

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"browser/netload"
	"browser/profile"
	"browser/tabproc/proto"
)

// TestTabHistory: a tab process's top-level visits go to its profile's
// browsing history with their titles, through server redirects (the
// typed URL is recorded as redirected); a reload of the document's own
// URL adds no visit, and one to a History-API-swapped URL is recorded
// (the tab's reload bit cannot vouch for it).
func TestTabHistory(t *testing.T) {
	skipUnavailable(t)
	var newLoads atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		case "/untitled":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<p>Untitled page</p>`))
			return
		case "/restore":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>Restored page</title>`))
			return
		case "/new":
			w.Header().Set("Content-Type", "text/html")
			if r.URL.RawQuery != "" {
				fmt.Fprintf(w, "<title>Reloaded page %d</title>", newLoads.Add(1))
				return
			}
			w.Write([]byte(`<title>New page</title><script>history.replaceState(null, "", "/new?view=1")</script>`))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>First</title>hi`))
	}))
	defer srv.Close()
	prof := profile.OpenInMemory()
	w := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Loader: netload.NewLoader(), Profile: prof, Scripting: true, OnFrame: w.onFrame, OnState: w.onState, Stderr: os.Stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	visits := func(n int) []profile.Visit {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			v := prof.History().Visits()
			if len(v) >= n && (n == 0 || v[len(v)-1].Title != "") {
				return v
			}
			if time.Now().After(deadline) {
				t.Fatalf("history: %+v, want %d titled visits", v, n)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	tab.Navigate(srv.URL + "/")
	w.until(t, "first", func(s proto.State, _ *image.RGBA) bool { return s.Title == "First" })
	v := visits(1)
	if v[0].URL != srv.URL+"/" || v[0].Title != "First" {
		t.Fatalf("first visit: %+v", v[0])
	}
	tab.Navigate(srv.URL + "/old")
	w.until(t, "redirected", func(s proto.State, _ *image.RGBA) bool {
		return s.Title == "New page" && s.URL == srv.URL+"/new?view=1"
	})
	v = visits(2)
	if last := v[len(v)-1]; last.URL != srv.URL+"/new" || last.Title != "New page" {
		t.Fatalf("redirected visit: %+v", last)
	}
	// A reload of the document's own URL adds no visit (the entry
	// exists). One to the URL the History API swapped in is recorded:
	// the tab's reload bit is its own word, and only the broker's
	// record of the committed document can vouch for a URL (unlike one
	// process, which reloads with the engine's own knowledge).
	n := len(prof.History().Visits())
	tab.Command(proto.Command{Op: proto.CmdReload})
	w.until(t, "reloaded", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Reloaded page 1" && !s.Loading })
	v = prof.History().Visits()
	if len(v) != n+1 || v[len(v)-1].URL != srv.URL+"/new?view=1" {
		t.Fatalf("reload of a replaceState URL: %d -> %d visits", n, len(v))
	}
	n = len(v)
	tab.Command(proto.Command{Op: proto.CmdReload})
	w.until(t, "reloaded again", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Reloaded page 2" && !s.Loading })
	if got := len(prof.History().Visits()); got != n {
		t.Fatalf("same-URL reload added visits: %d -> %d", n, got)
	}
	if err := tab.RestoreHistory([]proto.RestoreEntry{{URL: srv.URL + "/restore"}}, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	w.until(t, "restored", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Restored page" })
	if got := len(prof.History().Visits()); got != n {
		t.Fatalf("restore added visits: %d -> %d", n, got)
	}
	tab.Navigate(srv.URL + "/untitled")
	w.until(t, "untitled", func(s proto.State, _ *image.RGBA) bool {
		return s.URL == srv.URL+"/untitled" && s.Title == "" && !s.Loading
	})
	visitsAfterUntitled := prof.History().Visits()
	if last := visitsAfterUntitled[len(visitsAfterUntitled)-1]; last.URL != srv.URL+"/untitled" || last.Title != "" {
		t.Fatalf("untitled visit inherited a title: %+v", last)
	}
}
