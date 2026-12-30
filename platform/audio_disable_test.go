package platform

import (
	"errors"
	"testing"
)

// After DisableAudioOutput no stream is opened on the system: OpenAudio
// reports ErrNoAudio and OpenAudioOrSilent falls back to a silent one
// (#33: a sandboxed tab process on macOS crashed in CoreAudio).
func TestDisableAudioOutput(t *testing.T) {
	old := audioOff.Load()
	t.Cleanup(func() { audioOff.Store(old) })
	DisableAudioOutput()
	DisableAudioOutput() // twice is fine
	c := AudioConfig{SampleRate: 48000, Channels: 2}
	if s, err := OpenAudio(c); s != nil || !errors.Is(err, ErrNoAudio) {
		t.Fatalf("OpenAudio = %v, %v; want nil, ErrNoAudio", s, err)
	}
	s, warn, err := OpenAudioOrSilent(c)
	if err != nil || s == nil || !errors.Is(warn, ErrNoAudio) {
		t.Fatalf("OpenAudioOrSilent = %v, %v, %v; want a silent stream and an ErrNoAudio warning", s, warn, err)
	}
	s.Close()
}
