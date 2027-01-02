package ui

import (
	"browser/engine"
	"browser/tabproc/host"
)

// mediaSession passes the tab process's media session to the UI (the
// OS media controls), with the site the browser names for it; an
// earlier process's report is dropped.
func (p *remotePage) mediaSession(gen uint64, s host.MediaSession) {
	p.mediaMu.Lock() // see remotePage.mediaMu
	defer p.mediaMu.Unlock()
	p.mu.Lock()
	stale := gen != p.tabGen || p.closed || p.crashed != nil
	p.mu.Unlock()
	if stale || p.cfg.OnMediaSession == nil {
		return
	}
	p.cfg.OnMediaSession(engine.MediaSession{Title: s.Title, Artist: s.Artist, Album: s.Album, State: s.State, Actions: s.Actions,
		Duration: s.Duration, Position: s.Position, Rate: s.Rate, HasPosition: s.HasPosition, Origin: s.Origin, ArtworkImage: s.Artwork})
}

// MediaAction runs an action of the OS media controls in the tab
// process.
func (p *remotePage) MediaAction(action string, seekTime float64) {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.MediaAction(action, seekTime)
	}
}
