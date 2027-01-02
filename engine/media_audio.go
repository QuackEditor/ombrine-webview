package engine

// Page audio output: every stream a document opens (media elements and
// Web Audio contexts, through webHost.OpenAudio) is wrapped to watch for
// sound (Config.OnAudible, Chromium's "audible" tab state) and to apply
// the tab mute (Page.SetAudioMuted) without the page noticing
// (internal/audible): playback, clocks, muted and volume stay as they
// are; the samples written become silence.

import (
	"browser/internal/audible"
	"browser/platform"
)

// SetAudioMuted mutes (or unmutes) all of the page's audio output,
// frames included, without pausing playback or changing muted/volume as
// script sees them (Chromium tab mute). Safe from any goroutine.
func (p *Page) SetAudioMuted(muted bool) { p.audio.SetMuted(muted) }

// AudioMuted reports the tab mute state.
func (p *Page) AudioMuted() bool { return p.audio.Muted() }

// Audible reports whether the page currently produces sound.
func (p *Page) Audible() bool { return p.audio.Audible() }

// pageStream wraps one output stream of the page.
type pageStream struct {
	platform.AudioStream
	pa     *audible.Monitor
	report func(bool)
	quiet  []float32 // silence written while the tab is muted
}

func (p *Page) wrapAudio(s platform.AudioStream) platform.AudioStream {
	return &pageStream{AudioStream: s, pa: &p.audio, report: p.cfg.OnAudible}
}

func (s *pageStream) Write(p []float32) (int, error) {
	return s.AudioStream.Write(s.pa.Filter(p, &s.quiet, s.report))
}
