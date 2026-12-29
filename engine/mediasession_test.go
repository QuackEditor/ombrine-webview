package engine

import (
	"math"
	"slices"
	"sync"
	"testing"
)

// A page's Media Session reaches the OS controls (OnMediaSession), and
// their action runs the page's handler (with user activation when it
// starts playback); a frame's session shows when it plays and the
// top-level page has none; unloading ends it.
func TestMediaSessionReport(t *testing.T) {
	var mu sync.Mutex
	var got []MediaSession
	tp := newWebPage(t, func(c *Config) {
		c.OnMediaSession = func(s MediaSession) {
			mu.Lock()
			got = append(got, s)
			mu.Unlock()
		}
	})
	last := func() MediaSession {
		mu.Lock()
		defer mu.Unlock()
		if len(got) == 0 {
			return MediaSession{}
		}
		return got[len(got)-1]
	}
	srv := newServer(t, map[string]string{"/": `<title>p</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Song", artist: "Band", album: "LP", artwork: [{src: "/a.png"}, {src: "javascript:x"}]});
navigator.mediaSession.playbackState = "playing";
navigator.mediaSession.setActionHandler("nexttrack", () => { document.title = "next " + navigator.userActivation.isActive; });
navigator.mediaSession.setActionHandler("seekto", d => { document.title = "seek " + d.seekTime + " " + navigator.userActivation.isActive; });
navigator.mediaSession.setPositionState({duration: 200, position: 50, playbackRate: 1});
</script>`, "/other": `<title>o</title>`})
	tp.load(srv.URL + "/")
	tp.waitFor("the session", func(d *Doc) bool { return last().Title == "Song" && last().HasPosition })
	s := last()
	if s.Artist != "Band" || s.Album != "LP" || s.State != "playing" || s.Origin != srv.URL || s.Duration != 200 || s.Position < 50 || s.Position > 60 {
		t.Errorf("%+v", s)
	}
	if !slices.Equal(s.Actions, []string{"nexttrack", "seekto"}) {
		t.Errorf("actions %q", s.Actions)
	}
	if !slices.Equal(s.Artwork, []string{srv.URL + "/a.png"}) {
		t.Errorf("artwork %q", s.Artwork)
	}
	tp.MediaAction("seekto", 42) // no activation: it starts nothing
	tp.waitFor("seekto", func(d *Doc) bool { return d.Document().Title() == "seek 42 false" })
	tp.MediaAction("nexttrack", math.NaN())
	tp.waitFor("the handler", func(d *Doc) bool { return d.Document().Title() == "next true" })
	tp.MediaAction("bogus", 0) // ignored
	tp.load(srv.URL + "/other")
	tp.waitFor("no session", func(d *Doc) bool { return last().State == "none" })
}
