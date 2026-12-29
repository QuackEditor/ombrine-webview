//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
)

// about:search in a tab process: the browser makes the request for the
// page it committed, the tab builds the results page; its "next"
// request goes too. Another page gets no search.
func TestTabSearch(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path != "/html/" {
			w.Write([]byte(`<title>web</title>`))
			return
		}
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		w.Write([]byte(`<div class="result"><h2 class="result__title"><a class="result__a" href="https://go.dev/">Go</a></h2></div>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, SearchEndpoint: srv.URL + "/html/"})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate("about:search?q=gopher"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the results", func(s proto.State, _ *image.RGBA) bool {
		return strings.HasPrefix(s.Title, "gopher") && strings.HasPrefix(s.URL, "about:search?q=gopher")
	})
	if !tab.OnSearchPage() {
		t.Error("not on the search page")
	}
	mu.Lock()
	if len(queries) != 1 || queries[0] != "q=gopher" {
		t.Errorf("queries %q", queries)
	}
	mu.Unlock()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the web page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "web" })
	if tab.OnSearchPage() {
		t.Error("still on the search page")
	}
}
