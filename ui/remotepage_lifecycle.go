package ui

import (
	"browser/engine"
	"context"
	"time"
)

func (p *remotePage) Busy() time.Duration {
	if t := p.current(); t != nil {
		return t.Lifecycle().Busy
	}
	return 0
}
func (p *remotePage) MayPromptOnClose() bool {
	if t := p.current(); t != nil {
		return t.MayPromptOnClose()
	}
	return false
}
func (p *remotePage) MemoryWeight() int64 {
	if t := p.current(); t != nil {
		return t.Lifecycle().Weight
	}
	return 0
}
func (p *remotePage) StopScript() {
	if t := p.current(); t != nil {
		t.StopScript()
	}
}
func (p *remotePage) StopOutOfMemory() {
	if t := p.current(); t != nil {
		t.StopOutOfMemory()
	}
}

// Do supplies the read-only, discard-safe snapshot. Arbitrary live DOM
// manipulation remains local to the sandboxed engine.
func (p *remotePage) Do(ctx context.Context, fn func(*engine.Doc)) bool {
	t := p.current()
	if t == nil {
		return false
	}
	s, release, err := t.DiscardSnapshot(ctx)
	if err != nil {
		return false
	}
	defer release()
	fn(engine.NewDiscardSnapshotDoc(s.URL, s.ScrollX, s.ScrollY))
	return true
}
func (p *remotePage) RestoreDiscard(es []engine.SessionEntry, cur int, s engine.DiscardState, apply func(*engine.Doc)) {
	u, x, y := s.Location()
	if cur < 0 || cur >= len(es) || es[cur].URL != u || es[cur].Post {
		es = []engine.SessionEntry{{URL: u}}
		cur = 0
	}
	p.RestoreHistoryAt(es, cur, x, y)
}
