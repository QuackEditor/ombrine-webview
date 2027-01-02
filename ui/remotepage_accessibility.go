package ui

import "browser/a11y"

func (p *remotePage) SetAccessibility(m *a11y.Mirror) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.axMirror = m
	if p.tab != nil {
		p.tab.SetAccessibility(m)
	}
}
