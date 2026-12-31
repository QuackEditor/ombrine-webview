package ui

import (
	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
)

func (p *remotePage) ContentBlockLogID() uint64 {
	if t := p.current(); t != nil {
		_, _, _, id := t.ContentBlocking()
		return id
	}
	return 0
}
func (p *remotePage) ContentBlocking() (int, bool, bool) {
	if t := p.current(); t != nil {
		n, on, active, _ := t.ContentBlocking()
		return n, on, active
	}
	return 0, false, false
}
func (p *remotePage) JavaScriptNeeded() bool {
	if t := p.current(); t != nil {
		return t.JavaScriptState().Needed
	}
	return false
}
func (p *remotePage) JavaScriptTier() (profile.JSTier, int, bool) {
	if t := p.current(); t != nil {
		s := t.JavaScriptState()
		return profile.JSTier(s.Tier), s.Scripts, s.Known
	}
	return profile.JSBlocked, 0, false
}
func (p *remotePage) pick(q proto.Pick, fn func(engine.PickInfo, bool)) {
	if t := p.current(); t != nil {
		t.Pick(q, fn)
	} else if fn != nil {
		go fn(engine.PickInfo{}, false)
	}
}
func (p *remotePage) PickerHover(x, y int, fn func(engine.PickInfo)) {
	p.pick(proto.Pick{Op: "hover", X: x, Y: y}, func(i engine.PickInfo, _ bool) {
		if fn != nil {
			fn(i)
		}
	})
}
func (p *remotePage) PickerSelect(x, y int, fn func(engine.PickInfo)) {
	p.pick(proto.Pick{Op: "select", X: x, Y: y}, func(i engine.PickInfo, _ bool) {
		if fn != nil {
			fn(i)
		}
	})
}
func (p *remotePage) PickerParent(delta int, fn func(engine.PickInfo)) {
	p.pick(proto.Pick{Op: "parent", X: delta}, func(i engine.PickInfo, _ bool) {
		if fn != nil {
			fn(i)
		}
	})
}
func (p *remotePage) PickerPreview(filter string, hide bool, fn func(engine.PickInfo)) {
	p.pick(proto.Pick{Op: "preview", Filter: filter, Hide: hide}, func(i engine.PickInfo, _ bool) {
		if fn != nil {
			fn(i)
		}
	})
}
func (p *remotePage) PickerZap(x, y int, fn func(bool)) {
	p.pick(proto.Pick{Op: "zap", X: x, Y: y}, func(_ engine.PickInfo, ok bool) {
		if fn != nil {
			fn(ok)
		}
	})
}
func (p *remotePage) PickerUnzap(fn func(bool)) {
	p.pick(proto.Pick{Op: "unzap"}, func(_ engine.PickInfo, ok bool) {
		if fn != nil {
			fn(ok)
		}
	})
}
func (p *remotePage) PickerCommit(filter string) {
	p.pick(proto.Pick{Op: "commit", Filter: filter}, nil)
}
func (p *remotePage) PickerEnd()          { p.pick(proto.Pick{Op: "end"}, nil) }
func (p *remotePage) PickerUnlockScroll() { p.pick(proto.Pick{Op: "unlock"}, nil) }
