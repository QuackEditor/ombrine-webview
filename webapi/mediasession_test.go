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
