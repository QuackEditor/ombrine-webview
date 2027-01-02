package ui

import (
	"browser/engine"
	"browser/platform"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

func (p *remotePage) DesktopSite() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.desktop }
func (p *remotePage) SetDesktopSite(on bool) {
	p.mu.Lock()
	p.desktop = p.cfg.MobileViewport && on
	t := p.tab
	on = p.desktop
	p.mu.Unlock()
	if t != nil {
		n := int64(0)
		if on {
			n = 1
		}
		t.Command(proto.Command{Op: proto.CmdDesktopSite, N: n})
	}
}
func (p *remotePage) featureCommand(op uint8, n int64) {
	if t := p.current(); t != nil {
		t.Command(proto.Command{Op: op, N: n})
	}
}
func (p *remotePage) ToggleReader()    { p.featureCommand(proto.CmdReader, 0) }
func (p *remotePage) RecheckSpelling() { p.featureCommand(proto.CmdRecheckSpelling, 0) }
func (p *remotePage) PDFZoomStep(dir int) {
	p.featureCommand(proto.CmdPDFZoom, int64(max(-1, min(1, dir))))
}
func (p *remotePage) ReaderState() engine.ReaderState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return engine.ReaderState{Available: p.st.ReaderAvailable, Active: p.st.ReaderActive}
}
func (p *remotePage) PDFZoom() (float64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.PDFZoom, p.st.PDF
}
func (p *remotePage) ShowsPDFViewer() bool { _, ok := p.PDFZoom(); return ok }
func (p *remotePage) LayoutPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.LayoutPending
}
func (p *remotePage) TouchPanImmediate() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.st.TouchPan }
func (p *remotePage) ResponsivePreview() (int, int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.PreviewW, p.st.PreviewH, p.st.PreviewTouch
}
func (p *remotePage) SavePDFViewer() bool {
	if t := p.current(); t != nil && p.ShowsPDFViewer() {
		return t.SavePDFViewer()
	}
	return false
}
func (p *remotePage) ExternalDrag(e platform.DragEvent) {
	if t := p.current(); t != nil {
		t.ExternalDrag(e)
	}
}
func (p *remotePage) sendScreen(t *host.Tab) {
	s := proto.Screen{}
	if p.cfg.Screen != nil {
		s.Info, s.OK = p.cfg.Screen()
	}
	t.SetScreen(s)
}
func (p *remotePage) ScreenChanged() {
	if t := p.current(); t != nil {
		p.sendScreen(t)
	}
}
