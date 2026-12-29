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
	if s.Artist != "Band" || s.State != "playing" || s.Origin != srv.URL || len(s.Actions) != 1 || s.Actions[0] != "nexttrack" {
		t.Errorf("%+v", s)
	}
	if err := tab.MediaAction("nexttrack", math.NaN()); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the handler", func(st proto.State, _ *image.RGBA) bool { return st.Title == "next" })
	if tab.MediaAction("bogus", 0) == nil || tab.MediaAction("seekto", -1) == nil {
		t.Error("bad action sent")
	}
}
