//go:build (linux && !android && !nogpu) || (windows && !nogpu)

package host

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform/location"
	"browser/tabproc/proto"
)

// fakeLocation reports a fixed position each time it is poked.
type fakeLocation struct {
	mu      sync.Mutex
	precise []bool
	report  func(location.Fix, int)
}

func (l *fakeLocation) StartLocation(precise, high bool, report func(location.Fix, int)) func() {
	l.mu.Lock()
	l.precise = append(l.precise, precise)
	l.report = report
	l.mu.Unlock()
	go report(location.Fix{Latitude: 48.85, Longitude: 2.35, Accuracy: 10, Timestamp: time.Now().UnixMilli()}, 0)
	return func() {}
}

func (l *fakeLocation) poke() {
	l.mu.Lock()
	r := l.report
	l.mu.Unlock()
	if r != nil {
		r(location.Fix{Latitude: 48.85, Longitude: 2.35, Accuracy: 10, Timestamp: time.Now().UnixMilli()}, 0)
	}
}

// The page watches its position: the browser asks (no input needed for
// a first location prompt), and its approximate grant for this document
// gets the browser's coarsened positions; a stored precise allow gets
// the provider's; a block in Settings stops the watch.
func TestTabLocation(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Started a little after load: the stored decision reaches the
		// tab on commit, maybe after an inline script (tabproc/TODO.md).
		w.Write([]byte(`<!doctype html><title>t</title><script>
let n = 0
setTimeout(() => navigator.geolocation.watchPosition(p => document.title = "pos " + (++n) + " " + p.coords.latitude.toFixed(2),
  e => document.title = "error " + e.code), 200)
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	decision, precise := uint8(proto.DecisionAsk), false
	asked := 0
	loc := &fakeLocation{}
	w := newWatcher()
	tab, err := Start(Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnPermission: func(q proto.PermRequest, _ <-chan struct{}) proto.PermResult {
			mu.Lock()
			defer mu.Unlock()
			asked++
			if q.Kind != proto.PermLocation {
				return proto.PermResult{}
			}
			return proto.PermResult{Allow: true} // approximate, this document
		},
		PermState: func(string) proto.PermState {
			mu.Lock()
			defer mu.Unlock()
			return proto.PermState{Location: decision}
		},
		Location: loc,
		LocationDecision: func(string) (uint8, bool) {
			mu.Lock()
			defer mu.Unlock()
			return decision, precise
		},
		Coarsen: func(_ string, f location.Fix) (location.Fix, bool) {
			f.Latitude, f.Longitude, f.Accuracy = 48.5, 2.5, 5000
			return f, true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	title := func() string {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.state.Title
	}
	tab.Navigate(srv.URL + "/")
	w.until(t, "a position", func(s proto.State, _ *image.RGBA) bool { return s.Title != "t" && s.Title != "" })
	if got := title(); got != "pos 1 48.50" {
		t.Fatalf("approximate grant: %q, want the coarsened position", got)
	}
	loc.mu.Lock()
	if fmt.Sprint(loc.precise) != "[false]" {
		t.Fatalf("provider started precise=%v, want approximate", loc.precise)
	}
	loc.mu.Unlock()

	// A stored precise allow, on the next document: no prompt.
	mu.Lock()
	decision, precise = proto.DecisionAllow, true
	mu.Unlock()
	tab.Navigate(srv.URL + "/precise")
	w.until(t, "a precise position", func(s proto.State, _ *image.RGBA) bool { return s.Title == "pos 1 48.85" })
	mu.Lock()
	if asked != 1 {
		t.Fatalf("%d prompts, want 1", asked)
	}
	mu.Unlock()
	// Another decision changed (the tab's are sent again): the watch
	// goes on.
	tab.RefreshPermissions()
	time.Sleep(200 * time.Millisecond)
	loc.poke()
	w.until(t, "the watch kept", func(s proto.State, _ *image.RGBA) bool { return s.Title == "pos 2 48.85" })
	// Blocked in Settings: the watch ends at once.
	mu.Lock()
	decision = proto.DecisionBlock
	mu.Unlock()
	tab.RefreshPermissions()
	w.until(t, "the watch ended", func(s proto.State, _ *image.RGBA) bool { return s.Title == "error 1" })
}

// A location prompt withdrawn because the tab was hidden is asked again
// when it is shown, without input.
func TestTabLocationHidden(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><script>
navigator.geolocation.getCurrentPosition(p => document.title = "pos " + p.coords.latitude.toFixed(2), e => document.title = "error " + e.code)
</script>`))
	}))
	defer srv.Close()
	asked := make(chan (<-chan struct{}), 4)
	answer := make(chan proto.PermResult, 4)
	w := newWatcher()
	tab, err := Start(Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnPermission: func(q proto.PermRequest, cancel <-chan struct{}) proto.PermResult {
			asked <- cancel
			select {
			case r := <-answer:
				return r
			case <-cancel:
				return proto.PermResult{Dismissed: true}
			}
		},
		Location:         &fakeLocation{},
		LocationDecision: func(string) (uint8, bool) { return proto.DecisionAsk, false },
		Coarsen:          func(_ string, f location.Fix) (location.Fix, bool) { return f, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	var cancel <-chan struct{}
	select {
	case cancel = <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("no prompt")
	}
	tab.SetVisible(false)
	select {
	case <-cancel:
	case <-time.After(10 * time.Second):
		t.Fatal("the prompt was not withdrawn when hidden")
	}
	tab.SetVisible(true)
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("not asked again when shown")
	}
	answer <- proto.PermResult{Allow: true, Precise: true}
	w.until(t, "a position", func(s proto.State, _ *image.RGBA) bool { return s.Title == "pos 48.85" })
}

// silentLocation pauses while starting and never reports.
type silentLocation struct{ entered, release, stopped chan struct{} }

func (p *silentLocation) StartLocation(bool, bool, func(location.Fix, int)) func() {
	close(p.entered)
	<-p.release
	return func() { close(p.stopped) }
}

// A block while the provider starts stops it at once, though it never
// reports (a change before the stream waits is not missed).
func TestTabLocationRevokedWhileStarting(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<script>setTimeout(() => navigator.geolocation.watchPosition(() => {}, () => {}), 200)</script>`))
	}))
	defer srv.Close()
	p := &silentLocation{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	var mu sync.Mutex
	blocked := false
	tab, err := Start(Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), Location: p,
		LocationDecision: func(string) (uint8, bool) {
			mu.Lock()
			defer mu.Unlock()
			if blocked {
				return proto.DecisionBlock, false
			}
			return proto.DecisionAllow, true
		},
		PermState: func(string) proto.PermState { return proto.PermState{Location: proto.DecisionAllow} },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	select {
	case <-p.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the provider did not start")
	}
	mu.Lock()
	blocked = true
	mu.Unlock()
	tab.RefreshPermissions()
	close(p.release)
	select {
	case <-p.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("a revoked provider stays on")
	}
}
