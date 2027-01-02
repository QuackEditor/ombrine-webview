//go:build !quack

package engine

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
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

// The session's artwork: the declared size nearest 512 px first, fetched
// and decoded by the engine, at most 512 px on a side, and the same
// image in later reports.
func TestMediaSessionArtwork(t *testing.T) {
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
	big := image.NewRGBA(image.Rect(0, 0, 1024, 512))
	for i := range big.Pix {
		big.Pix[i] = 0xff
	}
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, big); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big.png", "/small.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes.Bytes())
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>p</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Song", artwork: [
	{src: "/small.png", sizes: "96x96"}, {src: "/big.png", sizes: "1024x512"}]});
navigator.mediaSession.playbackState = "playing";
setTimeout(() => { navigator.mediaSession.setPositionState({duration: 200, position: 5}) }, 300);
</script>`))
		}
	}))
	defer srv.Close()
	tp.load(srv.URL + "/")
	tp.waitFor("the artwork", func(d *Doc) bool { return last().ArtworkImage != nil })
	s := last()
	if !slices.Equal(s.Artwork, []string{srv.URL + "/big.png", srv.URL + "/small.png"}) {
		t.Errorf("artwork %q", s.Artwork)
	}
	if b := s.ArtworkImage.Bounds(); b.Dx() != 512 || b.Dy() != 256 {
		t.Errorf("artwork image %v", b)
	}
	img := s.ArtworkImage
	tp.waitFor("the position", func(d *Doc) bool { return last().HasPosition })
	if last().ArtworkImage != img {
		t.Error("the artwork image changed with the position")
	}
}

// The page chose the artwork, so its CSP applies to the fetch, as to
// any image: img-src, the default-src fallback and redirects.
func TestMediaSessionArtworkCSP(t *testing.T) {
	var pngBytes bytes.Buffer
	png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	var mu sync.Mutex
	hits := map[string]int{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits["other"+r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes.Bytes())
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/art.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes.Bytes())
		case "/redir.png":
			http.Redirect(w, r, other.URL+"/redirected.png", http.StatusFound)
		default:
			w.Header().Set("Content-Security-Policy", r.URL.Query().Get("csp"))
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<title>p</title><script>
navigator.mediaSession.metadata = new MediaMetadata({title: "Song", artwork: [{src: ` + "`" + `${new URLSearchParams(location.search).get("art")}` + "`" + `}]});
navigator.mediaSession.playbackState = "playing";
setTimeout(() => { document.title = "done" }, 1500);
</script>`))
		}
	}))
	defer srv.Close()
	for _, c := range []struct {
		name, csp, art, hit string
		allowed             bool
	}{
		{"img-src none", "img-src 'none'", srv.URL + "/art.png", "/art.png", false},
		{"default-src fallback", "default-src 'self' 'unsafe-inline'", other.URL + "/fallback.png", "other/fallback.png", false},
		{"redirect to a blocked host", "img-src 'self'", srv.URL + "/redir.png", "other/redirected.png", false},
		{"allowed", "img-src 'self'", srv.URL + "/art.png", "/art.png", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got atomic.Pointer[MediaSession]
			tp := newWebPage(t, func(cfg *Config) {
				cfg.OnMediaSession = func(s MediaSession) { got.Store(&s) }
			})
			mu.Lock()
			clear(hits)
			mu.Unlock()
			tp.load(srv.URL + "/?csp=" + url.QueryEscape(c.csp) + "&art=" + url.QueryEscape(c.art))
			if c.allowed {
				tp.waitFor("the artwork", func(d *Doc) bool { s := got.Load(); return s != nil && s.ArtworkImage != nil })
			} else {
				tp.waitFor("the page", func(d *Doc) bool { return d.Document().Title() == "done" })
				if s := got.Load(); s == nil || s.Title != "Song" {
					t.Fatalf("no session: %+v", s)
				} else if s.ArtworkImage != nil {
					t.Error("blocked artwork shown")
				}
			}
			mu.Lock()
			n := hits[c.hit]
			mu.Unlock()
			if c.allowed != (n > 0) {
				t.Errorf("%s fetched %d times", c.hit, n)
			}
		})
	}
}
