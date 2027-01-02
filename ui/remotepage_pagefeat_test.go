package ui

import (
	"browser/engine"
	"browser/tabproc/proto"
	"testing"
)

func TestRemoteFeatureState(t *testing.T) {
	var reader engine.ReaderState
	var zoom float64
	var active bool
	p := &remotePage{cfg: engine.Config{MobileViewport: true, OnReader: func(r engine.ReaderState) { reader = r }, OnPDFZoom: func(z float64, on bool) { zoom, active = z, on }}}
	p.SetDesktopSite(true)
	if !p.DesktopSite() {
		t.Fatal("desktop setting lost")
	}
	p.onState(proto.State{ReaderAvailable: true, ReaderActive: true, PDF: true, PDFZoom: 1.25, TouchPan: true, LayoutPending: true, PreviewW: 300, PreviewH: 500, PreviewTouch: true})
	if reader != p.ReaderState() || !reader.Active || zoom != 1.25 || !active || !p.ShowsPDFViewer() || !p.LayoutPending() || !p.TouchPanImmediate() {
		t.Fatal("state not propagated")
	}
	if w, h, touch := p.ResponsivePreview(); w != 300 || h != 500 || !touch {
		t.Fatal(w, h, touch)
	}
}
