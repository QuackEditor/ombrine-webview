package proto

// Camera, microphone and screen capture for tab processes: the browser
// lists the devices (with handles, never their system IDs), shows the
// prompt from its own list, opens the devices and streams what they
// capture (docs/tab-isolation.md, "Permissions in tab processes").

import (
	"encoding/binary"
	"math"
	"time"

	"browser/platform"
	"browser/tabproc/wire"
)

// Capture bounds.
const (
	MaxCaptureDevices = 32
	MaxDeviceFormats  = 64
	MaxHandle         = 64
	// MaxFrameBytes bounds one captured video frame (all planes).
	MaxFrameBytes = 32 << 20
	// MaxAudioChunk bounds the samples of one audio record.
	MaxAudioChunk = 8192
	// FrameHeadSize is the size of an encoded FrameHead.
	FrameHeadSize = 4*4 + 8 + 3*4 + 3*4 + 8 + 2
)

// Capture stream errors (a stream that ends otherwise: unavailable).
const (
	CaptureDenied   = "capture denied"
	CaptureNotFound = "capture device not found"
	CaptureBusy     = "capture device busy"
	CaptureLost     = "capture device lost"
	CaptureClosed   = "capture closed"
)

// EncodeDevices encodes the device list of KCaptureDevices.
func EncodeDevices(ds []platform.DeviceInfo) []byte {
	var w wire.Writer
	if len(ds) > MaxCaptureDevices {
		ds = ds[:MaxCaptureDevices]
	}
	w.U16(uint16(len(ds)))
	for _, d := range ds {
		w.Str(clip(d.ID, MaxHandle))
		w.U8(uint8(d.Kind))
		w.Str(clip(d.Label, maxShort))
		w.Str(clip(d.GroupID, MaxHandle))
		w.Bool(d.Default)
		fs := d.Formats
		if len(fs) > MaxDeviceFormats {
			fs = fs[:MaxDeviceFormats]
		}
		w.U16(uint16(len(fs)))
		for _, f := range fs {
			putFormat(&w, f)
		}
		w.U32(uint32(max(0, d.SampleRate)))
		w.U16(uint16(max(0, min(d.Channels, 64))))
		w.Str(clip(d.Facing, 32))
	}
	return w.Out()
}

func putFormat(w *wire.Writer, f platform.VideoFormat) {
	w.U16(uint16(max(0, min(f.Width, 0xffff))))
	w.U16(uint16(max(0, min(f.Height, 0xffff))))
	w.F64(f.FPS)
	w.U8(uint8(max(0, min(int(f.Pix), 255))))
}

func getFormat(r *wire.Reader) (platform.VideoFormat, bool) {
	f := platform.VideoFormat{Width: int(r.U16()), Height: int(r.U16()), FPS: r.F64(), Pix: platform.PixelFormat(r.U8())}
	ok := f.Width <= 8192 && f.Height <= 8192 && !math.IsNaN(f.FPS) && f.FPS >= 0 && f.FPS <= 240 && f.Pix <= platform.PixRGB24
	return f, ok
}

func DecodeDevices(b []byte) ([]platform.DeviceInfo, error) {
	r := wire.NewReader(b)
	n := int(r.U16())
	if n > MaxCaptureDevices {
		return nil, ErrBad
	}
	out := make([]platform.DeviceInfo, 0, n)
	for range n {
		d := platform.DeviceInfo{ID: r.Str(MaxHandle), Kind: platform.DeviceKind(r.U8()), Label: r.Str(maxShort), GroupID: r.Str(MaxHandle), Default: r.Bool()}
		nf := int(r.U16())
		if nf > MaxDeviceFormats || d.Kind < platform.AudioInput || d.Kind > platform.VideoInput {
			return nil, ErrBad
		}
		for range nf {
			f, ok := getFormat(r)
			if !ok {
				return nil, ErrBad
			}
			d.Formats = append(d.Formats, f)
		}
		d.SampleRate, d.Channels, d.Facing = int(r.U32()), int(r.U16()), r.Str(32)
		if d.SampleRate > 768000 {
			return nil, ErrBad
		}
		out = append(out, d)
	}
	if r.Done() != nil {
		return nil, ErrBad
	}
	return out, nil
}

// CameraOpen asks for a camera's frames (KCameraOpen): Handle from the
// device list, Want the format.
type CameraOpen struct {
	Handle string
	Want   platform.VideoFormat
}

func (c CameraOpen) Encode() []byte {
	var w wire.Writer
	w.Str(clip(c.Handle, MaxHandle))
	putFormat(&w, c.Want)
	return w.Out()
}

func DecodeCameraOpen(b []byte) (CameraOpen, error) {
	r := wire.NewReader(b)
	c := CameraOpen{Handle: r.Str(MaxHandle)}
	f, ok := getFormat(r)
	c.Want = f
	if r.Done() != nil || !ok {
		return CameraOpen{}, ErrBad
	}
	return c, nil
}

// DisplayOpen asks for the frames of the screen or window the user
// chose in the browser's prompt (KDisplayOpen).
type DisplayOpen struct {
	FPS    float64
	Cursor bool
}

func (d DisplayOpen) Encode() []byte {
	var w wire.Writer
	w.F64(d.FPS)
	w.Bool(d.Cursor)
	return w.Out()
}

func DecodeDisplayOpen(b []byte) (DisplayOpen, error) {
	r := wire.NewReader(b)
	d := DisplayOpen{FPS: r.F64(), Cursor: r.Bool()}
	if r.Done() != nil || math.IsNaN(d.FPS) || d.FPS < 0 || d.FPS > 240 {
		return DisplayOpen{}, ErrBad
	}
	return d, nil
}

// A video stream (KCameraOpen, KDisplayOpen) starts with the negotiated
// format (EncodeFormat), then has one FrameHead and its planes per frame.

func EncodeFormat(f platform.VideoFormat) []byte {
	var w wire.Writer
	putFormat(&w, f)
	return w.Out()
}

// FormatSize is the size of an encoded format.
const FormatSize = 2 + 2 + 8 + 1

func DecodeFormat(b []byte) (platform.VideoFormat, error) {
	r := wire.NewReader(b)
	f, ok := getFormat(r)
	if r.Done() != nil || !ok {
		return platform.VideoFormat{}, ErrBad
	}
	return f, nil
}

// FrameHead describes one frame of a video stream; its planes follow
// (Lens bytes each).
type FrameHead struct {
	Width, Height, Pix, Rotation int
	FPS                          float64
	Strides, Lens                [3]int
	Captured                     time.Time
	Planes                       uint16 // planes that follow
}

func (h FrameHead) Encode() []byte {
	b := make([]byte, 0, FrameHeadSize)
	for _, v := range []int{h.Width, h.Height, h.Pix, h.Rotation} {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	b = binary.LittleEndian.AppendUint64(b, math.Float64bits(h.FPS))
	for _, v := range h.Strides {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	for _, v := range h.Lens {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	b = binary.LittleEndian.AppendUint64(b, uint64(h.Captured.UnixNano()))
	return binary.LittleEndian.AppendUint16(b, h.Planes)
}

// DecodeFrameHead checks the frame's description: a valid format, plane
// lengths within MaxFrameBytes (RawFrame.Validate checks the rest).
func DecodeFrameHead(b []byte) (FrameHead, error) {
	if len(b) != FrameHeadSize {
		return FrameHead{}, ErrBad
	}
	u := func(i int) int { return int(binary.LittleEndian.Uint32(b[i*4:])) }
	h := FrameHead{Width: u(0), Height: u(1), Pix: u(2), Rotation: u(3)}
	h.FPS = math.Float64frombits(binary.LittleEndian.Uint64(b[16:]))
	total := 0
	for i := range 3 {
		h.Strides[i] = int(binary.LittleEndian.Uint32(b[24+i*4:]))
		h.Lens[i] = int(binary.LittleEndian.Uint32(b[36+i*4:]))
		if h.Lens[i] < 0 || h.Lens[i] > MaxFrameBytes || h.Strides[i] < 0 || h.Strides[i] > 1<<20 {
			return FrameHead{}, ErrBad
		}
		total += h.Lens[i]
	}
	h.Captured = time.Unix(0, int64(binary.LittleEndian.Uint64(b[48:])))
	h.Planes = binary.LittleEndian.Uint16(b[56:])
	if total > MaxFrameBytes || h.Planes > 3 || h.Width <= 0 || h.Height <= 0 || h.Width > 8192 || h.Height > 8192 ||
		h.Pix <= int(platform.PixUnknown) || h.Pix > int(platform.PixRGB24) || math.IsNaN(h.FPS) || h.FPS < 0 || h.FPS > 240 ||
		h.Rotation != 0 && h.Rotation != 90 && h.Rotation != 180 && h.Rotation != 270 {
		return FrameHead{}, ErrBad
	}
	return h, nil
}

// AudioOpen asks for a microphone's samples (KAudioOpen), or for what
// the system plays (Loopback, only with a shared screen's audio).
type AudioOpen struct {
	Handle                      string
	SampleRate, Channels, Frame int
	Voice, Loopback             bool
}

func (a AudioOpen) Encode() []byte {
	var w wire.Writer
	w.Str(clip(a.Handle, MaxHandle))
	w.U32(uint32(max(0, a.SampleRate)))
	w.U16(uint16(max(0, min(a.Channels, 0xffff))))
	w.U32(uint32(max(0, a.Frame)))
	w.Bool(a.Voice)
	w.Bool(a.Loopback)
	return w.Out()
}

func DecodeAudioOpen(b []byte) (AudioOpen, error) {
	r := wire.NewReader(b)
	a := AudioOpen{Handle: r.Str(MaxHandle), SampleRate: int(r.U32()), Channels: int(r.U16()), Frame: int(r.U32()), Voice: r.Bool(), Loopback: r.Bool()}
	if r.Done() != nil || a.SampleRate > 384000 || a.Channels > 8 || a.Frame > MaxAudioChunk {
		return AudioOpen{}, ErrBad
	}
	return a, nil
}

// AudioHead starts an audio stream: the configuration opened and what
// the system's capture path already does. Then come records of Frames
// frames: an AudioChunk head and its samples (float32, interleaved).
type AudioHead struct {
	SampleRate, Channels, Frames                   int
	EchoCancelled, NoiseSuppressed, GainControlled bool
	Latency                                        time.Duration
}

// AudioHeadSize is the size of an encoded AudioHead.
const AudioHeadSize = 4 + 2 + 4 + 3 + 8

func (a AudioHead) Encode() []byte {
	b := make([]byte, 0, AudioHeadSize)
	b = binary.LittleEndian.AppendUint32(b, uint32(a.SampleRate))
	b = binary.LittleEndian.AppendUint16(b, uint16(a.Channels))
	b = binary.LittleEndian.AppendUint32(b, uint32(a.Frames))
	for _, v := range []bool{a.EchoCancelled, a.NoiseSuppressed, a.GainControlled} {
		if v {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	return binary.LittleEndian.AppendUint64(b, uint64(a.Latency))
}

func DecodeAudioHead(b []byte) (AudioHead, error) {
	if len(b) != AudioHeadSize {
		return AudioHead{}, ErrBad
	}
	a := AudioHead{SampleRate: int(binary.LittleEndian.Uint32(b)), Channels: int(binary.LittleEndian.Uint16(b[4:])), Frames: int(binary.LittleEndian.Uint32(b[6:]))}
	a.EchoCancelled, a.NoiseSuppressed, a.GainControlled = b[10] == 1, b[11] == 1, b[12] == 1
	a.Latency = time.Duration(binary.LittleEndian.Uint64(b[13:]))
	if a.SampleRate < 8000 || a.SampleRate > 384000 || a.Channels < 1 || a.Channels > 8 || a.Frames < 1 ||
		a.Frames*a.Channels > MaxAudioChunk || b[10] > 1 || b[11] > 1 || b[12] > 1 || a.Latency < 0 || a.Latency > time.Minute {
		return AudioHead{}, ErrBad
	}
	return a, nil
}

// AudioChunkHeadSize: the device's frame position after the chunk and
// when (Unix nanoseconds), before each chunk of samples.
const AudioChunkHeadSize = 16

// CaptureRequest asks the browser to prompt for capture
// (KCapturePrompt) for the committed top-level origin: Cameras and
// Microphones are the device handles the page's constraints allow (none:
// any); MonitorAllowed and SelfAllowed: the page did not exclude whole
// screens or this tab.
type CaptureRequest struct {
	Origin                                    string
	Camera, Microphone, Display, DisplayAudio bool
	MonitorAllowed, SelfAllowed               bool
	Cameras, Microphones                      []string
}

func (c CaptureRequest) Encode() []byte {
	var w wire.Writer
	w.Str(clip(c.Origin, maxShort))
	for _, v := range []bool{c.Camera, c.Microphone, c.Display, c.DisplayAudio, c.MonitorAllowed, c.SelfAllowed} {
		w.Bool(v)
	}
	for _, l := range [][]string{c.Cameras, c.Microphones} {
		if len(l) > MaxCaptureDevices {
			l = l[:MaxCaptureDevices]
		}
		w.U16(uint16(len(l)))
		for _, h := range l {
			w.Str(clip(h, MaxHandle))
		}
	}
	return w.Out()
}

func DecodeCaptureRequest(b []byte) (CaptureRequest, error) {
	r := wire.NewReader(b)
	c := CaptureRequest{Origin: r.Str(maxShort), Camera: r.Bool(), Microphone: r.Bool(), Display: r.Bool(), DisplayAudio: r.Bool(), MonitorAllowed: r.Bool(), SelfAllowed: r.Bool()}
	for _, l := range []*[]string{&c.Cameras, &c.Microphones} {
		n := int(r.U16())
		if n > MaxCaptureDevices {
			return CaptureRequest{}, ErrBad
		}
		for range n {
			*l = append(*l, r.Str(MaxHandle))
		}
	}
	if r.Done() != nil || !c.Camera && !c.Microphone && !c.Display || c.Display && (c.Camera || c.Microphone) {
		return CaptureRequest{}, ErrBad
	}
	return c, nil
}

// CaptureDecision is the browser's answer: the handles of the chosen
// devices, or a shared screen (with its audio); Dismissed: closed
// without a choice.
type CaptureDecision struct {
	Allow, Dismissed      bool
	Camera, Microphone    string
	Display, DisplayAudio bool
	DisplayTab            bool // the user chose this tab
}

func (c CaptureDecision) Encode() []byte {
	var w wire.Writer
	w.Bool(c.Allow)
	w.Bool(c.Dismissed)
	w.Str(clip(c.Camera, MaxHandle))
	w.Str(clip(c.Microphone, MaxHandle))
	w.Bool(c.Display)
	w.Bool(c.DisplayAudio)
	w.Bool(c.DisplayTab)
	return w.Out()
}

func DecodeCaptureDecision(b []byte) (CaptureDecision, error) {
	r := wire.NewReader(b)
	c := CaptureDecision{Allow: r.Bool(), Dismissed: r.Bool(), Camera: r.Str(MaxHandle), Microphone: r.Str(MaxHandle), Display: r.Bool(), DisplayAudio: r.Bool(), DisplayTab: r.Bool()}
	if r.Done() != nil {
		return CaptureDecision{}, ErrBad
	}
	return c, nil
}
