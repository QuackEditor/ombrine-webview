//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"bytes"
	"image"
	"image/png"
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
	// The page reports as it goes: wait for both handlers, not just the
	// title.
	for s.Title != "Song" || len(s.Actions) < 2 {
		select {
		case s = <-got:
		case <-time.After(20 * time.Second):
			t.Fatalf("no full media session: %+v", s)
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

// The session's artwork reaches the browser from a tab process, at most
// proto.MaxArtworkSide a side, and goes with the next document (the tab
// clears it; the browser also drops it on commit, TestMediaArtworkMsg).
func TestTabMediaArtwork(t *testing.T) {
	skipUnavailable(t)
	art := image.NewRGBA(image.Rect(0, 0, 1024, 512))
	for i := range art.Pix {
		art.Pix[i] = byte(i * 7 / 3) // a pattern that compresses, not noise
	}
	var artPNG bytes.Buffer
	png.Encode(&artPNG, art)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/art.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(artPNG.Bytes())
		case "/plain":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>plain</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Bare"});
navigator.mediaSession.playbackState = "playing";
</script>`))
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>m</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Song", artwork: [{src: "/art.png", sizes: "1024x512", type: "image/png"}]});
navigator.mediaSession.playbackState = "playing";
</script>`))
		}
	}))
	defer srv.Close()
	got := make(chan MediaSession, 16)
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
	for s.Artwork == nil {
		select {
		case s = <-got:
		case <-time.After(20 * time.Second):
			t.Fatal("no artwork")
		}
	}
	if b := s.Artwork.Bounds(); s.Title != "Song" || b.Dx() != 512 || b.Dy() != 256 {
		t.Errorf("%q: artwork %v", s.Title, b)
	}
	if err := tab.Navigate(srv.URL + "/plain"); err != nil {
		t.Fatal(err)
	}
	for s.Title != "Bare" {
		select {
		case s = <-got:
		case <-time.After(20 * time.Second):
			t.Fatal("no session on the next document")
		}
	}
	if s.Artwork != nil {
		t.Error("the last document's artwork stayed")
	}
}
