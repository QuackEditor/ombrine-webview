package ui

// Display and accessibility preferences of a page in a tab process:
// dark mode, forced dark, media preferences (reduced motion, contrast,
// forced colors, text size), smooth scrolling and the screen's scale.
// The tab starts with them (host.Options.Display) and gets each change.

import (
	"slices"

	"browser/engine"
	"browser/tabproc/proto"
)

func displayOf(cfg engine.Config) proto.Display {
	d := proto.Display{PrefersDark: cfg.PrefersDark, ForcedDark: cfg.ForcedDark, DisplayScale: cfg.DisplayScale}
	if cfg.Profile != nil && cfg.Profile.Prefs() != nil {
		d.SmoothScroll = cfg.Profile.Prefs().Get().SmoothScroll
	}
	if cfg.NoSmoothScroll {
		d.SmoothScroll = false
	}
	setMedia(&d, cfg.MediaPrefs)
	return d
}

func setMedia(d *proto.Display, m engine.MediaPrefs) {
	d.FontScale, d.ReducedMotion, d.ReducedTransparency = m.FontScale, m.ReducedMotion, m.ReducedTransparency
	d.ForcedColors, d.Contrast, d.Palette = m.ForcedColors, m.Contrast, proto.EncodePalette(m.Palette)
}

func (p *remotePage) display() proto.Display {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.disp
}

// setDisplay changes the preferences and sends them to the tab.
func (p *remotePage) setDisplay(change func(*proto.Display)) {
	p.mu.Lock()
	old := p.disp
	change(&p.disp)
	d := p.disp
	same := equalDisplay(old, d)
	p.mu.Unlock()
	if same {
		return
	}
	if t := p.current(); t != nil && !p.isCrashed() {
		t.SetDisplay(d)
	}
}

func equalDisplay(a, b proto.Display) bool { return slices.Equal(a.Encode(), b.Encode()) }

func (p *remotePage) SetPrefersDark(dark bool) {
	p.setDisplay(func(d *proto.Display) { d.PrefersDark = dark })
}

func (p *remotePage) SetForcedDark(on bool) {
	p.setDisplay(func(d *proto.Display) { d.ForcedDark = on })
}

func (p *remotePage) SetSmoothScroll(on bool) {
	p.setDisplay(func(d *proto.Display) { d.SmoothScroll = on && !p.cfg.NoSmoothScroll })
}

func (p *remotePage) SetMediaPrefs(m engine.MediaPrefs) {
	p.setDisplay(func(d *proto.Display) { setMedia(d, m) })
}

func (p *remotePage) SetDisplayScale(scale float64) {
	if !(scale >= 0.25 && scale <= 8) {
		return
	}
	p.setDisplay(func(d *proto.Display) { d.DisplayScale = scale })
}

// AllowSelection lets the user select text the page made unselectable.
func (p *remotePage) AllowSelection() {
	if t := p.current(); t != nil && !p.isCrashed() {
		t.Command(proto.Command{Op: proto.CmdAllowSelection})
	}
}

// SetCaretBrowsing turns caret browsing on or off, now and in every
// process the tab starts later.
func (p *remotePage) SetCaretBrowsing(on bool) {
	p.mu.Lock()
	p.caret = on
	t := p.tab
	p.mu.Unlock()
	if t != nil && !p.isCrashed() {
		n := int64(0)
		if on {
			n = 1
		}
		t.Command(proto.Command{Op: proto.CmdCaretBrowsing, N: n})
	}
}
