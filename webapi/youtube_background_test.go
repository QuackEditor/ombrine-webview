package webapi_test

import (
	"testing"
	"time"

	"browser/dom"
	"browser/media/mediatest"
	"browser/webapi"
	"browser/webapi/webapitest"
)

func TestYouTubeBackgroundVisibility(t *testing.T) {
	for _, tc := range []struct {
		url string
		yt  bool
	}{
		{"https://youtube.com/watch?v=test", true},
		{"https://www.youtube.com/watch?v=test", true},
		{"https://m.youtube.com/watch?v=test", true},
		{"https://music.youtube.com/", true},
		{"https://www.youtube-nocookie.com/embed/test", true},
		{"http://WWW.YOUTUBE.COM:8080/", true},
		{"https://www.youtube.com./", true},
		{"https://example.test/", false},
		{"https://notyoutube.com/", false},
		{"https://youtube.com.example.test/", false},
		{"https://youtube.com@example.test/", false},
		{"https://youtube-nocookie.com.example.test/", false},
		{"https://example.test/youtube.com/", false},
		{"about:blank", false},
		{"data:text/html,youtube.com", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			e := webapitest.New(t, `<input id=i>`, webapitest.Options{
				URL: tc.url, Window: webapi.Options{Hidden: true},
			})
			t.Cleanup(e.W.Close)
			state := `[document.hidden, document.visibilityState, document.webkitHidden, document.webkitVisibilityState].join('|')`
			want := "true|hidden|true|hidden"
			if tc.yt {
				want = "false|visible|false|visible"
			}
			e.Expect(state, want)
			e.Run(`var changes=0, blurred=0, fieldBlurred=0, cleanup=0;
			  document.addEventListener('visibilitychange', () => changes++);
			  window.addEventListener('blur', () => blurred++);
			  i.addEventListener('blur', () => fieldBlurred++);
			  window.addEventListener('pagehide', () => cleanup++);
			  document.addEventListener('freeze', () => cleanup++);`)
			e.W.SetHidden(false)
			e.W.SetHidden(true)
			e.Expect(state, want)
			count := "2"
			if tc.yt {
				count = "0"
			}
			e.Expect("changes", count)
			e.W.FireEvent(e.W, "blur", false, false)
			if tc.yt {
				e.Expect("blurred", "0")
			} else {
				e.Expect("blurred", "1")
			}
			e.W.DispatchEvent(nil, dom.NewEvent("blur", false, false))
			if tc.yt {
				e.Expect("blurred", "0")
			} else {
				e.Expect("blurred", "2")
			}
			// Input focus and navigation cleanup keep their normal semantics.
			e.W.FireEvent(e.Doc.GetElementByID("i"), "blur", false, false)
			e.W.FireLifecycle("pagehide")
			e.W.FireDocumentEvent("freeze")
			e.Expect("fieldBlurred + ':' + cleanup", "1:2")
			noErrors(t, e)
		})
	}
}

func TestYouTubeBackgroundKeepsRealTimerThrottling(t *testing.T) {
	e := webapitest.New(t, `<body></body>`, webapitest.Options{URL: "https://www.youtube.com/watch?v=test"})
	t.Cleanup(e.W.Close)
	e.W.SetHidden(true)
	e.Expect("document.visibilityState", "visible")
	e.Run(`var ran=0; setTimeout(() => ran++, 25);`)
	e.Advance(25 * time.Millisecond)
	e.Expect("ran", "0")
	e.Advance(time.Second)
	e.Expect("ran", "1")
}

func TestYouTubeBackgroundFrameScope(t *testing.T) {
	for _, youtubeParent := range []bool{false, true} {
		parentURL, childURL := "https://example.test/", "https://www.youtube-nocookie.com/embed/test"
		if youtubeParent {
			parentURL, childURL = childURL, parentURL
		}
		parent := webapitest.New(t, `<iframe id=f></iframe>`, webapitest.Options{URL: parentURL})
		child := webapitest.New(t, `<body></body>`, webapitest.Options{URL: childURL})
		t.Cleanup(parent.W.Close)
		t.Cleanup(child.W.Close)
		child.W.SetFrameParent(parent.W, parent.Doc.GetElementByID("f"))
		child.W.SetHidden(true)
		want := "false"
		if youtubeParent {
			want = "true"
		}
		child.Expect("String(document.hidden)", want)
	}
}

func TestYouTubeBackgroundPauseAndUserControls(t *testing.T) {
	mediatest.Register()
	for _, site := range []string{"https://www.youtube.com/watch?v=test", "https://music.youtube.com/", "https://example.test/"} {
		t.Run(site, func(t *testing.T) {
			e := webapitest.New(t, `<body><button id=p>Pause</button></body>`, webapitest.Options{URL: site})
			t.Cleanup(e.W.Close)
			src := fakeDataURL(mediatest.Spec{Video: true, Audio: true, W: 16, H: 8, FPS: 5, Duration: 4 * time.Second})
			e.Run(mediaLog + `var v=document.createElement('video'); v.src='` + src + `'; document.body.appendChild(v);`)
			waitJS(t, e, "v.readyState === 4")
			// The compatibility policy never grants autoplay permission.
			e.Run(`var denied=false; v.play().catch(e => denied=e.name==='NotAllowedError');`)
			waitJS(t, e, "denied")
			n := e.Doc.GetElementsByTagName("video")[0]
			e.W.MediaCommand(n, "play", 0)
			waitJS(t, e, "!v.paused")
			e.W.SetHidden(true)
			e.Run(`v.pause()`)
			if site == "https://example.test/" {
				e.Expect("v.paused", "true")
				return
			}
			e.Expect("v.paused", "false")
			e.Advance(300 * time.Millisecond)
			e.Expect("v.currentTime > 0", "true")
			// Native controls and media-key handlers must stop background playback.
			e.W.MediaCommand(n, "pause", 0)
			e.Expect("v.paused", "true")
			e.Advance(500 * time.Millisecond)
			e.Expect("v.paused", "true")
			e.W.MediaCommand(n, "play", 0)
			e.Run(`navigator.mediaSession.setActionHandler('pause', () => v.pause());`)
			if !e.W.MediaSessionAction("pause") {
				t.Fatal("pause action not handled")
			}
			e.Expect("v.paused", "true")
			// A trusted input handler may pause even if hiding raced its dispatch.
			e.W.MediaCommand(n, "play", 0)
			e.Run(`p.onclick=() => v.pause()`)
			e.W.DispatchEvent(e.Doc.GetElementByID("p"), dom.NewEvent("click", true, true))
			e.Expect("v.paused", "true")
			// Returning to the tab restores ordinary script pause semantics.
			e.W.MediaCommand(n, "play", 0)
			e.W.SetHidden(false)
			e.Run(`v.pause()`)
			e.Expect("v.paused", "true")
			// Freezing a cached document still stops its player.
			e.W.MediaCommand(n, "play", 0)
			e.W.SetHidden(true)
			e.W.SetFrozen(true)
			e.W.SetFrozen(false)
			e.Expect("v.paused", "true")
			noErrors(t, e)
		})
	}
}
