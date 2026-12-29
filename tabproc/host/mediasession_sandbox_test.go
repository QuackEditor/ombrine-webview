//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/proto"
)

// A page's media session reaches the browser from a tab process, named
// with the site the browser committed, and the OS controls' action runs
// the page's handler.
func TestTabMediaSession(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>m</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Song", artist: "Band"});
navigator.mediaSession.playbackState = "playing";
navigator.mediaSession.setActionHandler("nexttrack", () => { document.title = "next"; });
navigator.mediaSession.setActionHandler("previoustrack", () => {
  // A live stream: an honest tab must not be killed for it.
  navigator.mediaSession.metadata = new MediaMetadata({title: "Live"});
  navigator.mediaSession.setPositionState({duration: Infinity, position: 0, playbackRate: 1});
  document.title = "live";
});
</script>`))
	}))
	defer srv.Close()
	got := make(chan MediaSession, 8)
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnMediaSession: func(s MediaSession) { got <- s }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	var s MediaSession
	for s.Title != "Song" {
		select {
		case s = <-got:
		case <-time.After(20 * time.Second):
			t.Fatal("no media session")
		}
	}
	if s.Artist != "Band" || s.State != "playing" || s.Origin != srv.URL || len(s.Actions) != 2 || s.Actions[0] != "previoustrack" || s.Actions[1] != "nexttrack" {
		t.Errorf("%+v", s)
	}
	if err := tab.MediaAction("nexttrack", math.NaN()); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the handler", func(st proto.State, _ *image.RGBA) bool { return st.Title == "next" })
	if tab.MediaAction("bogus", 0) == nil || tab.MediaAction("seekto", -1) == nil {
		t.Error("bad action sent")
	}
	if err := tab.MediaAction("previoustrack", math.NaN()); err != nil {
		t.Fatal(err)
	}
	for s.Title != "Live" {
		select {
		case s = <-got:
		case <-time.After(20 * time.Second):
			t.Fatal("no live session (tab killed?)")
		}
	}
	if s.HasPosition {
		t.Errorf("live: %+v", s)
	}
	w.until(t, "the tab alive", func(st proto.State, _ *image.RGBA) bool { return st.Title == "live" })
}
