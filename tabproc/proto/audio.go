package proto

import (
	"encoding/binary"
	"math"
	"time"

	"browser/tabproc/wire"
)

// Audio output of a page in a tab process. The tab cannot reach the
// system's sound service; it opens a stream in the browser
// (KAudioOutOpen), sends interleaved float32 samples (KAudioOutData)
// within the credit the browser grants (Queue frames outstanding at
// most), and controls it (KAudioOutCtl). The browser reports what it
// took and played (KAudioOutState), for A/V sync and flow control.

const (
	// MaxAudioOut bounds a tab's open output streams.
	MaxAudioOut = 8
	// MaxAudioOutChunk bounds the samples of one KAudioOutData.
	MaxAudioOutChunk = 16 << 10
	maxAudioErr      = 256
	maxAudioName     = 64
)

// Audio control operations (AudioOutCtl.Op).
const (
	AudioPause = 1 + iota
	AudioResume
	AudioFlush
	AudioDrain
	AudioClose
	maxAudioOp = AudioClose
)

// AudioOutOpen asks for an output stream (platform.AudioConfig).
type AudioOutOpen struct {
	SampleRate, Channels int
	ChannelMask          uint32
	Name                 string
	TargetLatency        time.Duration
}

func (a AudioOutOpen) Encode() []byte {
	var w wire.Writer
	w.U32(uint32(a.SampleRate))
	w.U8(uint8(min(max(a.Channels, 0), 255)))
	w.U32(a.ChannelMask)
	w.Str(clip(a.Name, maxAudioName))
	w.I64(int64(a.TargetLatency))
	return w.Out()
}

// validAudioFormat: platform.AudioConfig's ranges.
func validAudioFormat(rate, channels int) bool {
	return rate >= 8000 && rate <= 192000 && channels >= 1 && channels <= 8
}

func DecodeAudioOutOpen(b []byte) (AudioOutOpen, error) {
	r := wire.NewReader(b)
	a := AudioOutOpen{SampleRate: int(r.U32()), Channels: int(r.U8()), ChannelMask: r.U32(), Name: r.Str(maxAudioName)}
	lat := r.I64()
	if r.Done() != nil || !validAudioFormat(a.SampleRate, a.Channels) || lat < 0 || lat > int64(10*time.Second) {
		return AudioOutOpen{}, ErrBad
	}
	a.TargetLatency = time.Duration(lat)
	return a, nil
}

// AudioOutReady answers KAudioOutOpen: the stream's ID, its format and
// the credit (frames the tab may have sent and the browser not yet
// taken).
type AudioOutReady struct {
	ID                   uint32
	SampleRate, Channels int
	ChannelMask          uint32
	Queue                int
}

func (a AudioOutReady) Encode() []byte {
	var w wire.Writer
	w.U32(a.ID)
	w.U32(uint32(a.SampleRate))
	w.U8(uint8(a.Channels))
	w.U32(a.ChannelMask)
	w.U32(uint32(a.Queue))
	return w.Out()
}

func DecodeAudioOutReady(b []byte) (AudioOutReady, error) {
	r := wire.NewReader(b)
	a := AudioOutReady{ID: r.U32(), SampleRate: int(r.U32()), Channels: int(r.U8()), ChannelMask: r.U32(), Queue: int(r.U32())}
	if r.Done() != nil || a.ID == 0 || !validAudioFormat(a.SampleRate, a.Channels) || a.Queue <= 0 || a.Queue > a.SampleRate*10 {
		return AudioOutReady{}, ErrBad
	}
	return a, nil
}

// AudioOutData is samples for a stream: whole frames, finite values.
type AudioOutData struct {
	ID      uint32
	Samples []float32
}

// EncodeAudioOutData encodes at most MaxAudioOutChunk samples of p.
func EncodeAudioOutData(id uint32, p []float32) []byte {
	p = p[:min(len(p), MaxAudioOutChunk)]
	b := make([]byte, 0, 8+4*len(p))
	b = binary.LittleEndian.AppendUint32(b, id)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(p)))
	for _, v := range p {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	return b
}

// DecodeAudioOutData checks the size; non-finite samples become 0 and
// all are clamped to [-1, 1] (what a device plays).
func DecodeAudioOutData(b []byte) (AudioOutData, error) {
	if len(b) < 8 {
		return AudioOutData{}, ErrBad
	}
	id, un := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	// compared unsigned: on 32-bit targets int(un) may be negative
	if id == 0 || un == 0 || un > MaxAudioOutChunk || uint64(len(b)) != 8+4*uint64(un) {
		return AudioOutData{}, ErrBad
	}
	n := int(un)
	d := AudioOutData{ID: id, Samples: make([]float32, n)}
	for i := range d.Samples {
		v := math.Float32frombits(binary.LittleEndian.Uint32(b[8+4*i:]))
		if v != v { // NaN
			v = 0
		}
		d.Samples[i] = min(max(v, -1), 1) // ±Inf clamped
	}
	return d, nil
}

// AudioOutCtl is a control operation on a stream.
type AudioOutCtl struct {
	ID uint32
	Op uint8
}

func (a AudioOutCtl) Encode() []byte {
	var w wire.Writer
	w.U32(a.ID)
	w.U8(a.Op)
	return w.Out()
}

func DecodeAudioOutCtl(b []byte) (AudioOutCtl, error) {
	r := wire.NewReader(b)
	a := AudioOutCtl{ID: r.U32(), Op: r.U8()}
	if r.Done() != nil || a.ID == 0 || a.Op == 0 || a.Op > maxAudioOp {
		return AudioOutCtl{}, ErrBad
	}
	return a, nil
}

// AudioOutState is a stream's progress: Taken counts the frames the
// browser took from the tab so far (the credit is Queue minus what was
// sent and not taken), Played and Age its play position (played frames,
// measured Age before sending), Latency the delay from the browser's
// queue to the speaker. Ended: the stream is gone (Code and Err say
// why). It also answers KAudioOutCtl, so that the tab sees the new
// credit before the call returns.
type AudioOutState struct {
	ID            uint32
	Taken, Played int64
	Age, Latency  time.Duration
	Ended         bool
	Code          uint8 // AudioErrClosed, AudioErrLost (0: other)
	Err           string
}

// AudioOutState.Code values, and the KAudioOutCtl error texts they
// stand for (platform.ErrAudioClosed, ErrAudioLost).
const (
	AudioErrClosed = 1 + iota
	AudioErrLost
	maxAudioErrCode = AudioErrLost
)

func (a AudioOutState) Encode() []byte {
	var w wire.Writer
	w.U32(a.ID)
	w.I64(a.Taken)
	w.I64(a.Played)
	w.I64(int64(a.Age))
	w.I64(int64(a.Latency))
	w.Bool(a.Ended)
	w.U8(a.Code)
	w.Str(clip(a.Err, maxAudioErr))
	return w.Out()
}

func DecodeAudioOutState(b []byte) (AudioOutState, error) {
	r := wire.NewReader(b)
	a := AudioOutState{ID: r.U32(), Taken: r.I64(), Played: r.I64(), Age: time.Duration(r.I64()), Latency: time.Duration(r.I64()), Ended: r.Bool(), Code: r.U8(), Err: r.Str(maxAudioErr)}
	if r.Done() != nil || a.ID == 0 || a.Taken < 0 || a.Played < 0 || a.Age < 0 || a.Latency < 0 || a.Code > maxAudioErrCode {
		return AudioOutState{}, ErrBad
	}
	return a, nil
}
