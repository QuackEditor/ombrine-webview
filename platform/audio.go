package platform

import (
	"errors"
	"fmt"
	"sync/atomic"

	"browser/platform/headless"
	"browser/platform/internal/ptypes"
)

// Audio output. OpenAudio (per-OS file: audio_unix.go PulseAudio native
// protocol, audio_windows.go WASAPI shared mode, audio_darwin.go
// AudioQueue) opens a playback stream; on ErrNoAudio callers use
// headless.NewAudioStream (silent, real-time clock) so A/V sync keeps
// working without a device.
type (
	AudioConfig = ptypes.AudioConfig
	AudioStream = ptypes.AudioStream
)

// Audio errors (see ptypes).
var (
	ErrNoAudio     = ptypes.ErrNoAudio
	ErrAudioClosed = ptypes.ErrAudioClosed
	ErrAudioLost   = ptypes.ErrAudioLost
	ErrAudioFormat = ptypes.ErrAudioFormat
)

// DefaultChannelMask returns the WAVE channel mask assumed for n channels
// when AudioConfig.ChannelMask is 0.
func DefaultChannelMask(n int) uint32 { return ptypes.DefaultChannelMask(n) }

// audioOff is set by DisableAudioOutput.
var audioOff atomic.Bool

// DisableAudioOutput makes every later OpenAudio fail with an error
// wrapping ErrNoAudio, without touching the system's audio, so media
// plays silently (OpenAudioOrSilent). A sandboxed tab process calls it
// once at start-up: its sandbox denies the audio services, and on macOS
// CoreAudio crashes the process there instead of returning an error. It
// cannot be undone, and is safe to call more than once and from any
// goroutine.
func DisableAudioOutput() { audioOff.Store(true) }

// audioOut is set by SetAudioOutput.
var audioOut atomic.Pointer[func(AudioConfig) (AudioStream, error)]

// SetAudioOutput makes every later OpenAudio open its stream with open
// instead of the system's audio, even after DisableAudioOutput: a
// sandboxed tab process plays through the browser process, which owns
// the device (tabproc). nil restores the default. Goroutine-safe.
func SetAudioOutput(open func(AudioConfig) (AudioStream, error)) {
	if open == nil {
		audioOut.Store(nil)
		return
	}
	audioOut.Store(&open)
}

// OpenAudio opens a playback stream on the default output device
// (openAudio, per OS), or with the opener SetAudioOutput installed. It
// returns an error wrapping ErrNoAudio when no output is available, or
// after DisableAudioOutput.
func OpenAudio(c AudioConfig) (AudioStream, error) {
	if f := audioOut.Load(); f != nil {
		return (*f)(c)
	}
	if audioOff.Load() {
		return nil, fmt.Errorf("%w (audio output disabled in this process)", ErrNoAudio)
	}
	return openAudio(c)
}

// OpenAudioOrSilent opens a playback stream, falling back to a silent
// stream that consumes audio in real time when no audio output exists
// (as Chromium's fake audio sink does), so that playback and A/V sync
// still work. warn is non-nil when the fallback was used; the caller
// reports it once (console warning).
func OpenAudioOrSilent(c AudioConfig) (s AudioStream, warn error, err error) {
	s, err = OpenAudio(c)
	if err == nil {
		return s, nil, nil
	}
	if !errors.Is(err, ErrNoAudio) {
		return nil, nil, err
	}
	hs, herr := headless.NewAudioStream(c)
	if herr != nil {
		return nil, nil, herr
	}
	return hs, err, nil
}
