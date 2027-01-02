package host

import (
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/platform/headless"
	"browser/tabproc/proto"
)

// recStream is a silent real-time stream that records what it plays.
type recStream struct {
	*headless.AudioStream
	mu         sync.Mutex
	samples    int
	loud       bool
	closed     bool
	name       string
	flushDelay time.Duration // a device whose Flush takes this long
}

func (r *recStream) Write(p []float32) (int, error) {
	n, err := r.AudioStream.Write(p)
	r.mu.Lock()
	r.samples += n
	for _, v := range p[:n] {
		if v > 0.05 || v < -0.05 {
			r.loud = true
		}
	}
	r.mu.Unlock()
	return n, err
}

func (r *recStream) Flush() error {
	time.Sleep(r.flushDelay)
	return r.AudioStream.Flush()
}

func (r *recStream) Close() error {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	return r.AudioStream.Close()
}

// A page in a sandboxed tab plays sound: the browser opens the stream
// (with its own name), receives the samples and plays them at the
// device's pace; the stream closes with the tab.
func TestTabAudioOutput(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;height:300px"><script>
onclick = () => {
	const c = new AudioContext()
	const o = c.createOscillator()
	o.frequency.value = 440
	o.connect(c.destination)
	o.start()
	c.resume().then(() => { document.title = "playing" })
}
document.title = "ready"
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var streams []*recStream
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OpenAudio: func(c platform.AudioConfig) (platform.AudioStream, error) {
			hs, err := headless.NewAudioStream(c)
			if err != nil {
				return nil, err
			}
			r := &recStream{AudioStream: hs, name: c.Name}
			mu.Lock()
			streams = append(streams, r)
			mu.Unlock()
			return r, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	w.until(t, "the sound starting", func(s proto.State, _ *image.RGBA) bool { return s.Title == "playing" })
	deadline := time.Now().Add(15 * time.Second)
	var played int
	for time.Now().Before(deadline) {
		mu.Lock()
		played = 0
		loud := false
		for _, r := range streams {
			r.mu.Lock()
			played += r.samples
			loud = loud || r.loud
			r.mu.Unlock()
		}
		mu.Unlock()
		if played > 48000 && loud { // half a second of stereo at 48 kHz, or more
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	n := len(streams)
	mu.Unlock()
	if n == 0 || played <= 48000 {
		t.Fatalf("%d streams, %d samples played", n, played)
	}
	start := time.Now()
	time.Sleep(time.Second)
	mu.Lock()
	more := 0
	for _, r := range streams {
		r.mu.Lock()
		more += r.samples
		r.mu.Unlock()
	}
	mu.Unlock()
	// the device's pace (a real-time silent stream), not as fast as the
	// tab can render: about a second's worth more
	if rate := float64(more-played) / time.Since(start).Seconds(); rate < 20000 || rate > 1e6 {
		t.Errorf("played %.0f samples a second", rate)
	}
	tab.Close()
	mu.Lock()
	defer mu.Unlock()
	for _, r := range streams {
		r.mu.Lock()
		if !r.closed || r.name != "Ombrine" && r.name != "Ombrine call" {
			t.Errorf("stream %q closed %v", r.name, r.closed)
		}
		r.mu.Unlock()
	}
}

// wavTone is a mono 16-bit WAV of a 440 Hz tone.
func wavTone(rate int, d time.Duration) []byte {
	n := int(d.Seconds() * float64(rate))
	b := make([]byte, 0, 44+2*n)
	le32 := func(v int) { b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)) }
	le16 := func(v int) { b = append(b, byte(v), byte(v>>8)) }
	b = append(b, "RIFF"...)
	le32(36 + 2*n)
	b = append(b, "WAVEfmt "...)
	le32(16)
	le16(1)
	le16(1)
	le32(rate)
	le32(rate * 2)
	le16(2)
	le16(16)
	b = append(b, "data"...)
	le32(2 * n)
	for i := range n {
		v := int(12000 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		le16(v)
	}
	return b
}

// An <audio> element in a sandboxed tab plays, pauses, seeks and ends:
// the stream's pause, flush and drain go through the browser.
func TestTabAudioElement(t *testing.T) {
	skipUnavailable(t)
	// also on a device whose Flush is slow: the seek's Flush and the
	// play's Resume overlap
	for _, delay := range []time.Duration{0, 30 * time.Millisecond} {
		t.Run(delay.String(), func(t *testing.T) { testTabAudioElement(t, delay) })
	}
}

func testTabAudioElement(t *testing.T, flushDelay time.Duration) {
	wav := wavTone(16000, 1500*time.Millisecond)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tone.wav" {
			w.Header().Set("Content-Type", "audio/wav")
			w.Write(wav)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;height:300px">
<audio id=a src="/tone.wav" preload=auto></audio><script>
const a = document.getElementById("a")
let step = 0
a.onplaying = () => {
	if (step == 0) {
		step = 1
		setTimeout(() => { a.pause() }, 300)
	}
}
a.onpause = () => {
	if (step == 1) {
		step = 2
		document.title = "paused " + (a.currentTime > 0.1)
		a.currentTime = 1.0
		a.play()
	}
}
a.onended = () => { document.title = "ended " + step }
onclick = () => a.play()
a.oncanplaythrough = () => { document.title = "ready" }
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var streams []*recStream
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OpenAudio: func(c platform.AudioConfig) (platform.AudioStream, error) {
			hs, err := headless.NewAudioStream(c)
			if err != nil {
				return nil, err
			}
			r := &recStream{AudioStream: hs, name: c.Name, flushDelay: flushDelay}
			mu.Lock()
			streams = append(streams, r)
			mu.Unlock()
			return r, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the audio loaded", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	w.until(t, "the pause", func(s proto.State, _ *image.RGBA) bool { return s.Title == "paused true" })
	w.until(t, "the end after the seek", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ended 2" })
	mu.Lock()
	defer mu.Unlock()
	loud := false
	for _, r := range streams {
		r.mu.Lock()
		loud = loud || r.loud
		r.mu.Unlock()
	}
	if len(streams) == 0 || !loud {
		t.Errorf("%d streams, sound %v", len(streams), loud)
	}
}

// The tab mute and the speaker icon of a sandboxed tab are the
// browser's: muted, the device gets silence while the tab is still
// reported audible; unmuted, its sound plays; the tab's end reports
// not audible.
func TestTabAudioMuteAndAudible(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;height:300px"><script>
onclick = () => {
	const c = new AudioContext()
	const o = c.createOscillator()
	o.connect(c.destination)
	o.start()
	c.resume().then(() => { document.title = "playing" })
}
document.title = "ready"
</script>`))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var streams []*recStream
	var reports []bool
	var mute atomic.Bool
	mute.Store(true)
	w := newWatcher()
	tab, err := Start(Options{W: 200, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		Mute:      &mute,
		OnAudible: func(on bool) { mu.Lock(); reports = append(reports, on); mu.Unlock() },
		OpenAudio: func(c platform.AudioConfig) (platform.AudioStream, error) {
			hs, err := headless.NewAudioStream(c)
			if err != nil {
				return nil, err
			}
			r := &recStream{AudioStream: hs, name: c.Name}
			mu.Lock()
			streams = append(streams, r)
			mu.Unlock()
			return r, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	w.until(t, "the sound starting", func(s proto.State, _ *image.RGBA) bool { return s.Title == "playing" })
	played := func() (n int, loud bool) {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range streams {
			r.mu.Lock()
			n += r.samples
			loud = loud || r.loud
			r.mu.Unlock()
		}
		return n, loud
	}
	deadline := time.Now().Add(15 * time.Second)
	for !tab.Audible() || func() bool { n, _ := played(); return n < 24000 }() {
		if time.Now().After(deadline) {
			n, _ := played()
			t.Fatalf("muted: audible %v, %d samples played", tab.Audible(), n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, loud := played(); loud {
		t.Fatal("a muted tab's sound reached the device")
	}
	tab.SetAudioMuted(false)
	if mute.Load() {
		t.Fatal("SetAudioMuted did not set the shared flag")
	}
	for _, loud := played(); !loud; _, loud = played() {
		if time.Now().After(deadline) {
			t.Fatal("no sound after unmuting")
		}
		time.Sleep(50 * time.Millisecond)
	}
	tab.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(reports) != 2 || !reports[0] || reports[1] {
		t.Fatalf("audible reports %v, want [true false]", reports)
	}
}

// The tab's page follows the browser's Autoplay setting for its site:
// with "allow", a page's AudioContext runs with no input; with the
// standard policy it waits for a click.
func TestTabAutoplaySetting(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><script>
const c = new AudioContext()
c.resume()
setTimeout(() => { document.title = c.state }, 500)
</script>`))
	}))
	defer srv.Close()
	for _, c := range []struct {
		mode uint8
		want string
	}{{proto.AutoplayAllow, "running"}, {proto.AutoplayStandard, "suspended"}} {
		w := newWatcher()
		tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
			AutoplayMode: func(string) uint8 { return c.mode }})
		if err != nil {
			t.Fatal(err)
		}
		if err := tab.Navigate(srv.URL + "/"); err != nil {
			t.Fatal(err)
		}
		var got string
		w.until(t, "the context's state", func(s proto.State, _ *image.RGBA) bool {
			got = s.Title
			return s.Title == "running" || s.Title == "suspended"
		})
		if got != c.want {
			t.Errorf("mode %d: AudioContext %s, want %s", c.mode, got, c.want)
		}
		tab.Close()
	}
}
