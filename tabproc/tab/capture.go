package tab

// The page's cameras, microphones and screens: a capture backend for
// package platform whose devices are the browser's (host/capture.go).
// The tab knows devices by handles; the browser checks every open
// against its records and streams what it captures. Screens are always
// "the system's picker" here: the browser's prompt chose the source.

import (
	"browser/engine"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"math"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const captureCallTimeout = 10 * time.Second

type remoteCapture struct {
	t *tab

	mu       sync.Mutex
	watchers map[int]func()
	next     int
	watching bool    // the browser was told to watch
	blocked  [2]byte // the last blocked state reported
	self     bool    // the last self capture reported
}

func streamErr(err error) error {
	if err == nil {
		return platform.ErrCaptureClosed
	}
	switch err.Error() {
	case proto.CaptureDenied:
		return platform.ErrCaptureDenied
	case proto.CaptureNotFound:
		return platform.ErrDeviceNotFound
	case proto.CaptureBusy:
		return platform.ErrDeviceBusy
	case proto.CaptureLost:
		return platform.ErrDeviceLost
	}
	return platform.ErrCaptureClosed
}

func (c *remoteCapture) Devices() ([]platform.DeviceInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), captureCallTimeout)
	defer cancel()
	m, err := c.t.mux.Call(ctx, proto.KCaptureDevices, nil)
	if err != nil {
		return nil, platform.ErrNoCapture
	}
	return proto.DecodeDevices(m.Payload)
}

func (c *remoteCapture) WatchDevices(fn func()) (cancel func()) {
	c.mu.Lock()
	first := !c.watching
	c.watching = true
	c.mu.Unlock()
	if first {
		c.t.mux.Notify(proto.KCaptureWatch, nil) // the browser watches until the tab ends
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.watchers == nil {
		c.watchers = map[int]func(){}
	}
	c.next++
	id := c.next
	c.watchers[id] = fn
	return func() {
		c.mu.Lock()
		delete(c.watchers, id)
		c.mu.Unlock()
	}
}

// devicesChanged: the browser's KCaptureDevicesChanged.
func (c *remoteCapture) devicesChanged() {
	c.mu.Lock()
	fns := make([]func(), 0, len(c.watchers))
	for _, f := range c.watchers {
		fns = append(fns, f)
	}
	c.mu.Unlock()
	for _, f := range fns {
		go f()
	}
}

func (c *remoteCapture) RequestOSCapturePermission(platform.DeviceKind) error {
	return nil // the browser asks the system when it opens the device
}

func (c *remoteCapture) OpenCamera(id string, want platform.VideoFormat) (platform.VideoCapture, error) {
	return c.openVideo(proto.KCameraOpen, proto.CameraOpen{Handle: id, Want: want}.Encode())
}

func (c *remoteCapture) ScreenCapture(platform.Window) (platform.ScreenCapturer, error) {
	return remoteScreen{c}, nil
}

// openVideo starts a video stream and reads its format.
func (c *remoteCapture) openVideo(k wire.Kind, payload []byte) (platform.VideoCapture, error) {
	ctx, cancel := context.WithCancel(context.Background())
	_, body, err := c.t.mux.CallStream(ctx, k, payload)
	if err == nil && body == nil {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		cancel()
		return nil, streamErr(err)
	}
	b := make([]byte, proto.FormatSize)
	if _, err := io.ReadFull(body, b); err != nil {
		cancel()
		return nil, streamErr(err)
	}
	f, err := proto.DecodeFormat(b)
	if err != nil {
		cancel()
		return nil, platform.ErrCaptureFormat
	}
	return &remoteVideo{body: body, cancel: cancel, format: f, done: make(chan struct{})}, nil
}

type remoteVideo struct {
	body    io.ReadCloser
	cancel  context.CancelFunc
	format  platform.VideoFormat
	done    chan struct{}
	started bool
	mu      sync.Mutex
	err     error
}

func (v *remoteVideo) Format() platform.VideoFormat { return v.format }
func (v *remoteVideo) Done() <-chan struct{}        { return v.done }

func (v *remoteVideo) Err() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}

func (v *remoteVideo) Close() error {
	v.cancel()
	v.mu.Lock()
	started := v.started
	v.started = true
	v.mu.Unlock()
	if !started {
		close(v.done)
	}
	return nil
}

// Start reads the frames on its own goroutine and delivers them there.
func (v *remoteVideo) Start(deliver func(*platform.RawFrame)) error {
	v.mu.Lock()
	if v.started {
		v.mu.Unlock()
		return platform.ErrCaptureStarted
	}
	v.started = true
	v.mu.Unlock()
	go func() {
		defer close(v.done)
		defer v.cancel()
		head := make([]byte, proto.FrameHeadSize)
		var buf []byte
		for {
			if _, err := io.ReadFull(v.body, head); err != nil {
				v.end(err)
				return
			}
			h, err := proto.DecodeFrameHead(head)
			if err != nil {
				v.end(errors.New(proto.CaptureLost))
				return
			}
			total := h.Lens[0] + h.Lens[1] + h.Lens[2]
			if cap(buf) < total {
				buf = make([]byte, total)
			}
			buf = buf[:total]
			if _, err := io.ReadFull(v.body, buf); err != nil {
				v.end(err)
				return
			}
			f := &platform.RawFrame{Format: platform.VideoFormat{Width: h.Width, Height: h.Height, FPS: h.FPS, Pix: platform.PixelFormat(h.Pix)},
				Strides: h.Strides, Captured: h.Captured, Rotation: h.Rotation}
			off := 0
			for i := range int(h.Planes) {
				f.Planes[i] = buf[off : off+h.Lens[i] : off+h.Lens[i]]
				off += h.Lens[i]
			}
			if f.Validate() != nil {
				v.end(errors.New(proto.CaptureLost))
				return
			}
			deliver(f)
		}
	}()
	return nil
}

func (v *remoteVideo) end(err error) {
	v.mu.Lock()
	if v.err == nil {
		e := streamErr(err)
		if e != platform.ErrCaptureClosed {
			v.err = e
		}
	}
	v.mu.Unlock()
}

// remoteScreen: the browser's prompt chose the source, so this is a
// system picker (no sources, no thumbnails reach the tab).
type remoteScreen struct{ c *remoteCapture }

func (remoteScreen) SystemPicker() bool                         { return true }
func (remoteScreen) Sources() ([]platform.DisplaySource, error) { return nil, nil }
func (remoteScreen) Thumbnail(string, image.Point) (*image.RGBA, error) {
	return nil, platform.ErrDeviceNotFound
}

func (s remoteScreen) Open(_ string, fps float64, cursor bool) (platform.VideoCapture, error) {
	if math.IsNaN(fps) || fps < 0 || fps > 240 {
		fps = 30
	}
	return s.c.openVideo(proto.KDisplayOpen, proto.DisplayOpen{FPS: fps, Cursor: cursor}.Encode())
}

func (s remoteScreen) OpenWindow(fps float64, cursor bool) (platform.VideoCapture, error) {
	return s.Open("", fps, cursor)
}

func (c *remoteCapture) OpenAudioInput(cfg platform.AudioCaptureConfig) (platform.AudioCapture, error) {
	ctx, cancel := context.WithCancel(context.Background())
	q := proto.AudioOpen{Handle: cfg.DeviceID, SampleRate: cfg.SampleRate, Channels: cfg.Channels, Frame: cfg.Frames, Voice: cfg.Voice, Loopback: cfg.Loopback}
	_, body, err := c.t.mux.CallStream(ctx, proto.KAudioOpen, q.Encode())
	if err == nil && body == nil {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		cancel()
		return nil, streamErr(err)
	}
	hb := make([]byte, proto.AudioHeadSize)
	if _, err := io.ReadFull(body, hb); err != nil {
		cancel()
		return nil, streamErr(err)
	}
	h, err := proto.DecodeAudioHead(hb)
	if err != nil {
		cancel()
		return nil, platform.ErrCaptureFormat
	}
	a := &remoteAudio{head: h, cancel: cancel, done: make(chan struct{}),
		cfg: platform.AudioCaptureConfig{DeviceID: cfg.DeviceID, SampleRate: h.SampleRate, Channels: h.Channels, Frames: h.Frames, Voice: cfg.Voice, Loopback: cfg.Loopback}}
	a.cond = sync.NewCond(&a.mu)
	go a.read(body)
	return a, nil
}

// maxAudioBuffer bounds the samples waiting for Read (2 s of 48 kHz
// stereo); older ones are dropped, as the system's backends do.
const maxAudioBuffer = 2 * 48000 * 2

type remoteAudio struct {
	head   proto.AudioHead
	cfg    platform.AudioCaptureConfig
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	cond   *sync.Cond
	buf    []float32
	frames int64
	at     time.Time
	err    error
	closed bool
}

func (a *remoteAudio) read(body io.ReadCloser) {
	defer close(a.done)
	defer a.cancel()
	n := a.head.Frames * a.head.Channels
	b := make([]byte, proto.AudioChunkHeadSize+4*n)
	for {
		if _, err := io.ReadFull(body, b); err != nil {
			a.mu.Lock()
			if a.err == nil {
				a.err = streamErr(err)
			}
			a.cond.Broadcast()
			a.mu.Unlock()
			return
		}
		pos := int64(binary.LittleEndian.Uint64(b))
		at := time.Unix(0, int64(binary.LittleEndian.Uint64(b[8:])))
		a.mu.Lock()
		for i := range n {
			v := math.Float32frombits(binary.LittleEndian.Uint32(b[proto.AudioChunkHeadSize+4*i:]))
			if v != v || v > 1 || v < -1 { // NaN or out of range: clamp
				v = max(-1, min(1, v))
				if v != v {
					v = 0
				}
			}
			a.buf = append(a.buf, v)
		}
		if over := len(a.buf) - maxAudioBuffer; over > 0 {
			over += (a.head.Channels - over%a.head.Channels) % a.head.Channels
			a.buf = append(a.buf[:0], a.buf[over:]...)
		}
		if pos >= 0 {
			a.frames, a.at = pos, at
		}
		a.cond.Broadcast()
		a.mu.Unlock()
	}
}

func (a *remoteAudio) Read(p []float32) (int, error) {
	if len(p) == 0 || len(p)%a.head.Channels != 0 {
		return 0, platform.ErrCaptureFormat
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.buf) < len(p) {
		if a.closed {
			return 0, platform.ErrCaptureClosed
		}
		if a.err != nil {
			return 0, a.err
		}
		a.cond.Wait()
	}
	copy(p, a.buf)
	a.buf = append(a.buf[:0], a.buf[len(p):]...)
	return len(p), nil
}

func (a *remoteAudio) Position() (int64, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frames, a.at
}

func (a *remoteAudio) Latency() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.head.Latency + time.Duration(len(a.buf)/a.head.Channels)*time.Second/time.Duration(a.head.SampleRate)
}

func (a *remoteAudio) Processing() platform.AudioProcessingFlags {
	return platform.AudioProcessingFlags{EchoCancelled: a.head.EchoCancelled, NoiseSuppressed: a.head.NoiseSuppressed, GainControlled: a.head.GainControlled}
}

func (a *remoteAudio) Config() platform.AudioCaptureConfig { return a.cfg }
func (a *remoteAudio) Done() <-chan struct{}               { return a.done }

func (a *remoteAudio) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err == platform.ErrCaptureClosed {
		return nil
	}
	return a.err
}

func (a *remoteAudio) Close() error {
	a.cancel()
	a.mu.Lock()
	a.closed = true
	a.cond.Broadcast()
	a.mu.Unlock()
	return nil
}

// captureState is the engine's OnCaptureState: the browser counts the
// open devices itself; the tab only reports a refusal by a stored block
// (the browser checks the block), once per change.
func (t *tab) captureState(s engine.CaptureState) {
	b := [2]byte{}
	if s.CameraBlocked {
		b[0] = 1
	}
	if s.MicrophoneBlocked {
		b[1] = 1
	}
	self := s.Screen && s.Surface == "browser"
	t.capture.mu.Lock()
	changed := b != t.capture.blocked
	t.capture.blocked = b
	selfChanged := self != t.capture.self
	t.capture.self = self
	t.capture.mu.Unlock()
	if changed && b != [2]byte{} {
		t.mux.Notify(proto.KCaptureBlocked, b[:])
	}
	if selfChanged {
		v := byte(0)
		if self {
			v = 1
		}
		t.mux.Notify(proto.KCaptureSelf, []byte{v}) // the page captures this tab
	}
}
