package ui

import (
	"net/url"

	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
)

// The speaker icon and tab mute for a tab process: the browser plays
// the tab's sound itself (tabproc/host/audio.go), so it watches and
// mutes it there, whatever the tab process does.

// SetAudioMuted mutes or unmutes the tab's sound in every tab process
// of the page, one starting included: they share the flag
// (tabaudio.go syncMute).
func (p *remotePage) SetAudioMuted(muted bool) { p.mute.Store(muted) }

// AudioMuted reports the tab mute state.
func (p *remotePage) AudioMuted() bool { return p.mute.Load() }

// audible passes a tab process's audible state to the UI: from the
// process last started, installed or still starting (its sound plays
// already), unless it ended; an earlier process's report is dropped
// (audibleReset ends what it reported).
func (p *remotePage) audible(gen uint64, on bool) {
	p.audibleMu.Lock()
	defer p.audibleMu.Unlock()
	p.mu.Lock()
	stale := p.closed || gen != p.startGen || gen == p.tabGen && p.crashed != nil
	p.mu.Unlock()
	if stale || p.audibleOn == on {
		return
	}
	p.audibleOn = on
	if p.cfg.OnAudible != nil {
		p.cfg.OnAudible(on)
	}
}

// audibleReset reports not audible if the UI was last told otherwise:
// the tab process ended or another one replaced it.
func (p *remotePage) audibleReset() {
	p.audibleMu.Lock()
	defer p.audibleMu.Unlock()
	if !p.audibleOn {
		return
	}
	p.audibleOn = false
	if p.cfg.OnAudible != nil {
		p.cfg.OnAudible(false)
	}
}

// autoplayMode is the Autoplay setting for a tab process's top-level
// document at topURL (host.Options.AutoplayMode): as an in-browser page
// of this profile would use (engine.AutoplayModeForURL).
func (p *remotePage) autoplayMode(topURL string) uint8 {
	u, err := url.Parse(topURL)
	if err != nil {
		u = nil
	}
	var ps *profile.PrefStore
	if p.cfg.Profile != nil {
		ps = p.cfg.Profile.Prefs()
	}
	switch engine.AutoplayModeForURL(ps, u) {
	case engine.AutoplayAllow:
		return proto.AutoplayAllow
	case engine.AutoplayBlockAudio:
		return proto.AutoplayBlockAudio
	case engine.AutoplayBlockAll:
		return proto.AutoplayBlockAll
	}
	return proto.AutoplayStandard
}
