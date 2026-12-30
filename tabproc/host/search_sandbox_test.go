//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// about:search in a tab process: the browser makes the request for the
// page it committed, the tab builds the results page. Another page gets
// no search; the user's Back to the search page does.
func TestTabSearch(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var queries []string
	failing := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path != "/html/" {
			w.Write([]byte(`<title>web</title>`))
			return
		}
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		f := failing
		mu.Unlock()
		if f {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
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
	if err := tab.Command(proto.Command{Op: proto.CmdBack}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the results again", func(s proto.State, _ *image.RGBA) bool {
		return strings.HasPrefix(s.Title, "gopher") && !s.Loading
	})
	mu.Lock()
	if len(queries) != 2 {
		t.Errorf("queries after Back %q", queries)
	}
	mu.Unlock()
	if !tab.OnSearchPage() {
		t.Error("Back: not on the search page")
	}
	// A failed search after Back still leaves the page its record:
	// Forward works.
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the web page again", func(s proto.State, _ *image.RGBA) bool { return s.Title == "web" })
	mu.Lock()
	failing = true
	mu.Unlock()
	if err := tab.Command(proto.Command{Op: proto.CmdBack}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the failed results", func(s proto.State, _ *image.RGBA) bool {
		return strings.HasPrefix(s.Title, "gopher") && !s.Loading
	})
	if err := tab.Command(proto.Command{Op: proto.CmdForward}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "Forward to the web page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "web" && !s.Loading })
}

// Back to an empty about:search (no terms, nothing fetched) still gives
// it its record: the address bar shows it.
func TestTabSearchEmptyBack(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>web</title>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, SearchEndpoint: srv.URL + "/html/"})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate("about:search"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the search page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Search" && !s.Loading })
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the web page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "web" })
	if err := tab.Command(proto.Command{Op: proto.CmdBack}); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the search page again", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Search" && !s.Loading })
	deadline := time.Now().Add(5 * time.Second)
	for !tab.OnSearchPage() {
		if time.Now().After(deadline) {
			t.Fatal("Back: not on the search page")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The search request follows no redirect: the other site gets nothing
// (no cookies, no response for the tab).
func TestTabSearchNoRedirect(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	other := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		other++
		mu.Unlock()
		w.Write([]byte("private"))
	}))
	defer elsewhere.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/account", http.StatusFound)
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
	w.until(t, "the search page", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "gopher") && !s.Loading })
	mu.Lock()
	defer mu.Unlock()
	if other != 0 {
		t.Errorf("the redirect was followed (%d requests)", other)
	}
}

// A new search replaces one still in flight (a slow endpoint).
func TestTabSearchReplaces(t *testing.T) {
	skipUnavailable(t)
	var mu sync.Mutex
	var queries []string
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		mu.Lock()
		queries = append(queries, q)
		mu.Unlock()
		if q == "slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}))
	defer srv.Close()
	defer close(release)
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, SearchEndpoint: srv.URL + "/html/"})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate("about:search?q=slow"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(queries)
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no first request")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tab.Navigate("about:search?q=fast"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the second search", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "fast") && !s.Loading })
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 2 || queries[1] != "fast" {
		t.Errorf("queries %q", queries)
	}
}
