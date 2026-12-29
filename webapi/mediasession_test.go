//go:build !quack

package webapi_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"browser/media/mediatest"
	"browser/webapi/webapitest"
)

// Media that played audibly gives the window a media session the OS
// controls show (without metadata too), and their defaults act on it;
// muted media gives none.
func TestMediaSessionDefaults(t *testing.T) {
	mediatest.Register()
	e := webapitest.New(t, `<body></body>`, webapitest.Options{URL: "https://example.test/"})
	t.Cleanup(e.W.Close)
	src := fakeDataURL(mediatest.Spec{Video: true, Audio: true, W: 16, H: 8, FPS: 5, Duration: 4 * time.Second})
	e.Run(`var v=document.createElement('video'); v.src='` + src + `'; document.body.appendChild(v);
var m=document.createElement('video'); m.muted=true; m.src='` + src + `'; document.body.appendChild(m);`)
	waitJS(t, e, "v.readyState === 4 && m.readyState === 4")
	vs := e.Doc.GetElementsByTagName("video")
	e.W.MediaCommand(vs[1], "play", 0) // the muted one
	waitJS(t, e, "!m.paused")
	if s := e.W.MediaSession(); s.State != "none" {
		t.Errorf("muted media: %+v", s)
	}
	e.W.MediaCommand(vs[0], "play", 0)
	waitJS(t, e, "!v.paused")
	s := e.W.MediaSession()
	if s.State != "playing" || !s.HasPosition || s.Duration != 4 || s.Rate != 1 {
		t.Errorf("%+v", s)
	}
	if !slices.Equal(s.Actions, []string{"play", "pause", "seekbackward", "seekforward", "seekto", "stop"}) {
		t.Errorf("actions %q", s.Actions)
	}
	if !e.W.MediaSessionDefault("seekto", 3) {
		t.Fatal("seekto")
	}
	waitJS(t, e, "Math.abs(v.currentTime - 3) < 0.5")
	if !e.W.MediaSessionDefault("pause", math.NaN()) {
		t.Fatal("pause")
	}
	e.Expect("v.paused", "true")
	if s := e.W.MediaSession(); s.State != "paused" || s.Rate != 0 {
		t.Errorf("paused: %+v", s)
	}
	if e.W.MediaSessionDefault("nexttrack", math.NaN()) {
		t.Error("nexttrack has no default")
	}
	// The page's metadata and its word on the state
	e.Run(`navigator.mediaSession.metadata = new MediaMetadata({title: "T"}); navigator.mediaSession.playbackState = "playing";`)
	if s := e.W.MediaSession(); s.Title != "T" || s.State != "playing" {
		t.Errorf("metadata: %+v", s)
	}
}

// A live stream's position state (infinite duration) gives no position;
// non-finite positions and rates are TypeErrors.
func TestMediaSessionLivePosition(t *testing.T) {
	e := webapitest.New(t, `<body></body>`, webapitest.Options{URL: "https://example.test/"})
	t.Cleanup(e.W.Close)
	e.Run(`navigator.mediaSession.metadata = new MediaMetadata({title: "Live"});
navigator.mediaSession.playbackState = "playing";
navigator.mediaSession.setPositionState({duration: Infinity, position: 5, playbackRate: 1});
var errs = [];
for (const st of [{duration: 10, position: NaN}, {duration: 10, playbackRate: Infinity}, {duration: 10, playbackRate: NaN}]) {
  try { navigator.mediaSession.setPositionState(st); errs.push("none") } catch (e) { errs.push(e.name) }
}`)
	if s := e.W.MediaSession(); s.State != "playing" || s.HasPosition || s.Duration != 0 || s.Position != 0 {
		t.Errorf("live: %+v", s)
	}
	waitJS(t, e, `errs.join() === "TypeError,TypeError,TypeError"`)
	e.Run(`navigator.mediaSession.setPositionState({duration: 100, position: 1, playbackRate: 20})`)
	if s := e.W.MediaSession(); s.HasPosition {
		t.Errorf("rate out of range: %+v", s)
	}
}

// A page that sets the position once and pauses later: the controls
// keep the time it played, not the position setPositionState gave.
func TestMediaSessionPositionAtPause(t *testing.T) {
	e := webapitest.New(t, `<body></body>`, webapitest.Options{URL: "https://example.test/"})
	t.Cleanup(e.W.Close)
	e.Run(`navigator.mediaSession.metadata = new MediaMetadata({title: "Song"});
navigator.mediaSession.playbackState = "playing";
navigator.mediaSession.setPositionState({duration: 100, position: 10, playbackRate: 2});`)
	if s := e.W.MediaSession(); s.State != "playing" || s.Position < 10 || s.Position > 11 {
		t.Fatalf("playing: %+v", s)
	}
	time.Sleep(300 * time.Millisecond)
	e.Run(`navigator.mediaSession.playbackState = "paused"`)
	s := e.W.MediaSession()
	if s.State != "paused" || s.Position < 10.5 || s.Position > 12 || s.Rate != 0 {
		t.Fatalf("paused: %+v", s)
	}
	time.Sleep(200 * time.Millisecond)
	if s2 := e.W.MediaSession(); s2.Position != s.Position {
		t.Errorf("paused position moved: %v then %v", s.Position, s2.Position)
	}
	// playing, then no session for a while, then paused: only the
	// time played counts
	e.Run(`navigator.mediaSession.setPositionState({duration: 100, position: 10, playbackRate: 1});
navigator.mediaSession.playbackState = "playing";`)
	e.W.MediaSession()
	e.Run(`navigator.mediaSession.playbackState = "none"`)
	if s := e.W.MediaSession(); s.State != "none" {
		t.Fatalf("none: %+v", s)
	}
	time.Sleep(400 * time.Millisecond)
	e.Run(`navigator.mediaSession.playbackState = "paused"`)
	if s := e.W.MediaSession(); s.Position < 10 || s.Position > 10.2 {
		t.Errorf("after none: %+v", s)
	}
}
