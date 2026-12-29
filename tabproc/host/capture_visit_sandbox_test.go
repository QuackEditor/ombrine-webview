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

// twoCameras adds a second camera (the fake one under another ID) and
// a screen whose open waits for release.
type twoCameras struct {
	*headless.CaptureSet
	opening chan struct{} // a screen open started
	release chan struct{}
}

const secondCamera = "fake-camera-1"

func (c *twoCameras) Devices() ([]platform.DeviceInfo, error) {
	ds, err := c.CaptureSet.Devices()
	for _, d := range ds {
		if d.ID == headless.FakeCameraID {
			d.ID, d.Label, d.Default = secondCamera, "Second camera", false
			ds = append(ds, d)
			break
		}
	}
	return ds, err
}

func (c *twoCameras) OpenCamera(id string, want platform.VideoFormat) (platform.VideoCapture, error) {
	if id == secondCamera {
		id = headless.FakeCameraID
	}
	return c.CaptureSet.OpenCamera(id, want)
}

func (c *twoCameras) ScreenCapture(w platform.Window) (platform.ScreenCapturer, error) {
	sc, err := c.CaptureSet.ScreenCapture(w)
	if err != nil || c.release == nil {
		return sc, err
	}
	return slowScreen{sc, c}, nil
}

type slowScreen struct {
	platform.ScreenCapturer
	c *twoCameras
}

func (s slowScreen) Open(id string, fps float64, cursor bool) (platform.VideoCapture, error) {
	s.c.opening <- struct{}{}
	<-s.c.release
	return s.ScreenCapturer.Open(id, fps, cursor)
}

type capRig struct {
	tab  *Tab
	w    *watcher
	set  *twoCameras
	mu   sync.Mutex
	asks []CapturePrompt
	live []CaptureLive
	cam  uint8 // the stored camera decision
}

func startCapRig(t *testing.T, page string, choose func(CapturePrompt) CaptureChoice, slow bool) (*capRig, string) {
	t.Helper()
	return startCapRigWith(t, page, choose, slow, proto.DecisionAsk)
}

func startCapRigWith(t *testing.T, page string, choose func(CapturePrompt) CaptureChoice, slow bool, cam uint8) (*capRig, string) {
	t.Helper()
	skipUnavailable(t)
	fake, err := headless.NewCaptureSet(headless.CaptureOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rig := &capRig{w: newWatcher(), set: &twoCameras{CaptureSet: fake}, cam: cam}
	if slow {
		rig.set.opening, rig.set.release = make(chan struct{}, 1), make(chan struct{})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0"><button id=b style="display:block;width:160px;height:100px">go</button><script>` + page + `</script>`))
	}))
	t.Cleanup(srv.Close)
	rig.tab, err = Start(Options{W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: rig.w.onFrame, OnState: rig.w.onState,
		Capture: rig.set,
		PermState: func(string) proto.PermState {
			rig.mu.Lock()
			defer rig.mu.Unlock()
			return proto.PermState{Camera: rig.cam}
		},
		CaptureDecision: func(string) (uint8, uint8) {
			rig.mu.Lock()
			defer rig.mu.Unlock()
			return rig.cam, proto.DecisionAsk
		},
		OnCapturePrompt: func(p CapturePrompt, _ <-chan struct{}) CaptureChoice {
			rig.mu.Lock()
			rig.asks = append(rig.asks, p)
			rig.mu.Unlock()
			return choose(p)
		},
		OnCaptureState: func(l CaptureLive) {
			rig.mu.Lock()
			rig.live = append(rig.live, l)
			rig.mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rig.tab.Close)
	rig.tab.Navigate(srv.URL + "/")
	return rig, srv.URL
}

func (r *capRig) title() string {
	r.w.mu.Lock()
	defer r.w.mu.Unlock()
	return r.w.state.Title
}

func (r *capRig) waitTitle(t *testing.T, what string, want func(string) bool) string {
	t.Helper()
	r.w.until(t, what, func(s proto.State, _ *image.RGBA) bool { return want(s.Title) })
	return r.title()
}

func (r *capRig) lastLive() CaptureLive {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.live) == 0 {
		return CaptureLive{}
	}
	return r.live[len(r.live)-1]
}

func not(s string) func(string) bool { return func(t string) bool { return t != s } }

// "Allow this time" is for the visit, as in one process: after Stop the
// page opens the camera again without a prompt, and may switch to
// another camera.
func TestTabCaptureVisitGrant(t *testing.T) {
	rig, _ := startCapRig(t, `
const md = navigator.mediaDevices
async function run() {
  try {
    let s = await md.getUserMedia({video: true})
    const first = s.getVideoTracks()[0]
    const ended = new Promise(r => first.onended = r)
    document.title = "live"
    await ended
    s = await md.getUserMedia({video: true})
    const id = s.getVideoTracks()[0].getSettings().deviceId
    const cams = (await md.enumerateDevices()).filter(d => d.kind == "videoinput")
    const other = cams.find(d => d.deviceId != id)
    const s2 = await md.getUserMedia({video: {deviceId: {exact: other.deviceId}}})
    document.title = "ok " + cams.length + " " + (s2.getVideoTracks()[0].getSettings().deviceId == other.deviceId) + " " + other.label
  } catch (e) { document.title = "error " + e.name }
}
run()`, func(p CapturePrompt) CaptureChoice {
		if len(p.Cameras) == 0 {
			return CaptureChoice{}
		}
		return CaptureChoice{Allow: true, Camera: p.Cameras[0].ID}
	}, false)
	if got := rig.waitTitle(t, "the camera", func(s string) bool { return s != "t" && s != "" }); got != "live" {
		t.Fatalf("%q", got)
	}
	rig.tab.StopCapture(true, false)
	got := rig.waitTitle(t, "a second camera", func(s string) bool { return s != "live" })
	if got != "ok 2 true Second camera" {
		t.Fatalf("%q", got)
	}
	rig.mu.Lock()
	defer rig.mu.Unlock()
	if len(rig.asks) != 1 || len(rig.asks[0].Cameras) != 2 {
		t.Fatalf("prompts %+v", rig.asks)
	}
}

// "Allow always", then the user sets the site back to Ask: the camera
// closes, as in one process.
func TestTabCaptureStoredAllowReset(t *testing.T) {
	var rig *capRig
	rig, _ = startCapRig(t, `
navigator.mediaDevices.getUserMedia({video: true}).then(s => {
  s.getVideoTracks()[0].onended = () => document.title = "ended"
  document.title = "live"
}, e => document.title = "error " + e.name)`, func(p CapturePrompt) CaptureChoice {
		rig.mu.Lock()
		rig.cam = proto.DecisionAllow // the browser stored it
		rig.mu.Unlock()
		return CaptureChoice{Allow: true, Remember: true, Camera: p.Cameras[0].ID}
	}, false)
	if got := rig.waitTitle(t, "the camera", func(s string) bool { return s != "t" && s != "" }); got != "live" {
		t.Fatalf("%q", got)
	}
	// (No refresh for the stored allow first: WatchPermissions runs
	// later, maybe after the reset.)
	rig.mu.Lock()
	rig.cam = proto.DecisionAsk
	rig.mu.Unlock()
	rig.tab.RefreshPermissions()
	if got := rig.waitTitle(t, "the camera closed", not("live")); got != "ended" {
		t.Fatalf("%q", got)
	}
}

// Stop while the screen is still opening (the system's picker): the
// screen is not shared when the open returns.
func TestTabDisplayStopWhileOpening(t *testing.T) {
	rig, _ := startCapRig(t, `
b.onclick = () => navigator.mediaDevices.getDisplayMedia({video: true}).then(s => {
  document.title = "shared " + s.getVideoTracks()[0].readyState
  s.getVideoTracks()[0].onended = () => document.title = "ended"
}, e => document.title = "error " + e.name)`, func(p CapturePrompt) CaptureChoice {
		return CaptureChoice{Allow: true, DisplayID: headless.FakeScreenID, DisplayKind: platform.DisplayMonitor}
	}, true)
	rig.w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	click(rig.tab, 80, 50)
	select {
	case <-rig.set.opening:
	case <-time.After(10 * time.Second):
		t.Fatal("the screen did not open")
	}
	rig.tab.StopCapture(false, true)
	close(rig.set.release)
	got := rig.waitTitle(t, "the answer", not("t"))
	if got != "error NotAllowedError" && got != "ended" {
		t.Fatalf("%q", got)
	}
	time.Sleep(200 * time.Millisecond)
	if l := rig.lastLive(); l.Screen {
		t.Fatalf("indicators %+v", l)
	}
}

// "This tab" with its audio gives the page an audio track; a page that
// excluded this tab is not offered it.
func TestTabDisplayThisTab(t *testing.T) {
	rig, _ := startCapRig(t, `
let n = 0
b.onclick = () => {
  n++
  const o = n == 1 ? {video: true, audio: true} : {video: true, selfBrowserSurface: "exclude", monitorTypeSurfaces: "exclude"}
  navigator.mediaDevices.getDisplayMedia(o).then(s => {
    const k = n
    s.getVideoTracks()[0].onended = () => document.title = k + " ended"
    document.title = n + " v=" + s.getVideoTracks().length + " a=" + s.getAudioTracks().length
  }, e => document.title = n + " error " + e.name)
}`, func(p CapturePrompt) CaptureChoice {
		return CaptureChoice{Allow: true, DisplayTab: true, DisplayAudio: true}
	}, false)
	rig.w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	click(rig.tab, 80, 50)
	if got := rig.waitTitle(t, "this tab", not("t")); got != "1 v=1 a=1" {
		t.Fatalf("%q", got)
	}
	// The indicators show it; their Stop ends it.
	deadline := time.Now().Add(10 * time.Second)
	for l := rig.lastLive(); !l.Screen || l.Surface != "browser"; l = rig.lastLive() {
		if time.Now().After(deadline) {
			t.Fatalf("indicators %+v", l)
		}
		time.Sleep(10 * time.Millisecond)
	}
	rig.tab.StopCapture(false, true)
	if got := rig.waitTitle(t, "stopped", not("1 v=1 a=1")); got != "1 ended" {
		t.Fatalf("%q", got)
	}
	time.Sleep(50 * time.Millisecond) // a new activation
	click(rig.tab, 80, 50)
	if got := rig.waitTitle(t, "excluded", func(s string) bool { return s != "1 ended" }); got != "2 error NotAllowedError" {
		t.Fatalf("%q", got)
	}
	rig.mu.Lock()
	defer rig.mu.Unlock()
	if len(rig.asks) != 2 || !rig.asks[0].SelfAllowed || !rig.asks[0].MonitorAllowed || rig.asks[1].SelfAllowed || rig.asks[1].MonitorAllowed {
		t.Fatalf("prompts %+v", rig.asks)
	}
}

// devicechange reaches a page that only listens for it.
func TestTabDeviceChange(t *testing.T) {
	rig, _ := startCapRig(t, `
navigator.mediaDevices.addEventListener("devicechange", () => document.title = "changed")
document.title = "listening"`, func(CapturePrompt) CaptureChoice { return CaptureChoice{} }, false)
	rig.waitTitle(t, "the page", func(s string) bool { return s == "listening" })
	deadline := time.Now().Add(10 * time.Second)
	for rig.title() != "changed" {
		if time.Now().After(deadline) {
			t.Fatal("no devicechange")
		}
		rig.set.Unplug(headless.FakeMicID)
		time.Sleep(100 * time.Millisecond)
		rig.set.Plug(headless.FakeMicID)
		time.Sleep(100 * time.Millisecond)
	}
}

// A request refused by a stored block shows the blocked state (the
// tab's engine refused it); lifting the block clears it. A "Block"
// chosen in the prompt shows it too.
func TestTabCaptureBlocked(t *testing.T) {
	page := `
let n = 0
function ask() { n++; navigator.mediaDevices.getUserMedia({video: true}).then(() => document.title = n + " live", e => document.title = n + " " + e.name) }
ask()
b.onclick = ask`
	rig, origin := startCapRigBlocked(t, page)
	if got := rig.waitTitle(t, "the refusal", func(s string) bool { return s != "t" && s != "" }); got != "1 NotAllowedError" {
		t.Fatalf("%q", got)
	}
	waitLive := func(what string, ok func(CaptureLive) bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !ok(rig.lastLive()) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, rig.lastLive())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitLive("blocked", func(l CaptureLive) bool { return l.CameraBlocked && !l.MicrophoneBlocked && l.Origin == origin })
	rig.mu.Lock()
	if len(rig.asks) != 0 {
		t.Fatalf("a stored block prompted: %+v", rig.asks)
	}
	rig.mu.Unlock()
	rig.mu.Lock()
	rig.cam = proto.DecisionAllow // the address bar's "allow"
	rig.mu.Unlock()
	rig.tab.RefreshPermissions()
	waitLive("lifted", func(l CaptureLive) bool { return !l.CameraBlocked })
	rig.mu.Lock()
	rig.cam = proto.DecisionAsk
	rig.mu.Unlock()
	rig.tab.RefreshPermissions()
	time.Sleep(50 * time.Millisecond)
	click(rig.tab, 80, 50) // asks; the prompt answers Block
	if got := rig.waitTitle(t, "the refusal", not("1 NotAllowedError")); got != "2 NotAllowedError" {
		t.Fatalf("%q", got)
	}
	waitLive("blocked in the prompt", func(l CaptureLive) bool { return l.CameraBlocked })
}

// startCapRigBlocked: the camera is blocked for the site from the start.
func startCapRigBlocked(t *testing.T, page string) (*capRig, string) {
	var rig *capRig
	var origin string
	rig, origin = startCapRigWith(t, page, func(CapturePrompt) CaptureChoice { return CaptureChoice{} }, false, proto.DecisionBlock)
	return rig, origin
}
