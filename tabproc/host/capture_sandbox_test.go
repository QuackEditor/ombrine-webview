//go:build (linux && !android && !nogpu) || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/platform/headless"
	"browser/tabproc/proto"
)

// The page asks for the camera and microphone: the browser prompts from
// its own devices (labels the tab never set), the page's tracks get the
// browser's frames and samples, the indicators follow what the browser
// opened, and Stop ends the tracks. A new document closes devices.
func TestTabCapture(t *testing.T) {
	skipUnavailable(t)
	set, err := headless.NewCaptureSet(headless.CaptureOptions{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><video id=v autoplay muted></video><script>
navigator.mediaDevices.getUserMedia({video: true, audio: true}).then(s => {
  const vt = s.getVideoTracks()[0], at = s.getAudioTracks()[0]
  vt.onended = () => document.title = "ended"
  v.srcObject = s
  v.onloadeddata = () => document.title = "frames " + v.videoWidth + " " + at.readyState + " " + vt.label
}, e => document.title = "error " + e.name)
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var prompts []CapturePrompt
	var lives []CaptureLive
	w := newWatcher()
	tab, err := Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		Capture:         set,
		CaptureDecision: func(string) (uint8, uint8) { return proto.DecisionAsk, proto.DecisionAsk },
		OnCapturePrompt: func(p CapturePrompt, _ <-chan struct{}) CaptureChoice {
			mu.Lock()
			prompts = append(prompts, p)
			mu.Unlock()
			if len(p.Cameras) == 0 || len(p.Microphones) == 0 {
				return CaptureChoice{}
			}
			return CaptureChoice{Allow: true, Camera: p.Cameras[0].ID, Microphone: p.Microphones[0].ID}
		},
		OnCaptureState: func(l CaptureLive) {
			mu.Lock()
			lives = append(lives, l)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "frames", func(s proto.State, _ *image.RGBA) bool { return s.Title != "t" && s.Title != "" })
	w.mu.Lock()
	title := w.state.Title
	w.mu.Unlock()
	mu.Lock()
	if len(prompts) != 1 || prompts[0].Origin != srv.URL || prompts[0].Cameras[0].ID == headless.FakeCameraID || prompts[0].Cameras[0].Label == "" {
		t.Fatalf("prompts %+v", prompts)
	}
	label := prompts[0].Cameras[0].Label
	mu.Unlock()
	if title != "frames 640 live "+label {
		t.Fatalf("page: %q", title)
	}
	mu.Lock()
	last := lives[len(lives)-1]
	mu.Unlock()
	if !last.Camera || !last.Microphone || last.Origin != srv.URL {
		t.Fatalf("indicators %+v", last)
	}

	tab.StopCapture(true, false)
	w.until(t, "the tracks ended", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ended" })
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		last = lives[len(lives)-1]
		mu.Unlock()
		if !last.Camera && !last.Microphone || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if last.Camera || last.Microphone {
		t.Fatalf("indicators after Stop %+v", last)
	}
	_ = platform.VideoInput
}

// Screen sharing after a click: the browser's prompt chose the screen;
// the page gets its frames once per prompt.
func TestTabDisplayCapture(t *testing.T) {
	skipUnavailable(t)
	set, err := headless.NewCaptureSet(headless.CaptureOptions{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0"><video id=v autoplay muted style="width:10px;height:10px"></video>
<button id=b style="display:block;width:160px;height:100px">share</button><script>
b.onclick = () => navigator.mediaDevices.getDisplayMedia({video: true}).then(s => {
  v.srcObject = s
  v.onloadeddata = () => document.title = "screen " + v.videoWidth
}, e => document.title = "error " + e.name)
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var prompts []CapturePrompt
	var lives []CaptureLive
	w := newWatcher()
	tab, err := Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		Capture:         set,
		CaptureDecision: func(string) (uint8, uint8) { return proto.DecisionAsk, proto.DecisionAsk },
		OnCapturePrompt: func(p CapturePrompt, _ <-chan struct{}) CaptureChoice {
			mu.Lock()
			prompts = append(prompts, p)
			mu.Unlock()
			return CaptureChoice{Allow: true, DisplayID: headless.FakeScreenID, DisplayKind: platform.DisplayMonitor}
		},
		OnCaptureState: func(l CaptureLive) {
			mu.Lock()
			lives = append(lives, l)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	click(tab, 80, 60)
	w.until(t, "the screen", func(s proto.State, _ *image.RGBA) bool { return s.Title != "t" })
	w.mu.Lock()
	title := w.state.Title
	w.mu.Unlock()
	if title != "screen 1280" {
		t.Fatalf("page: %q", title)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(prompts) != 1 || !prompts[0].Display || prompts[0].CanRemember {
		t.Fatalf("prompts %+v", prompts)
	}
	if l := lives[len(lives)-1]; !l.Screen || l.Surface != "monitor" {
		t.Fatalf("indicators %+v", l)
	}
}
