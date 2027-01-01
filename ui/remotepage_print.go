package ui

import (
	"context"
	"image"

	"browser/engine"
)

func (p *remotePage) BeginPrint() {
	if t := p.current(); t != nil {
		t.BeginPrint()
	}
}

func (p *remotePage) EndPrint() {
	if t := p.current(); t != nil {
		t.EndPrint()
	}
}

func (p *remotePage) PrintPreview(ctx context.Context, s engine.PrintSettings, scale float64, maxPages int) ([]*image.RGBA, engine.PrintInfo, error) {
	t := p.current()
	if t == nil {
		return nil, engine.PrintInfo{}, errNoPrint
	}
	return t.PrintPreview(ctx, s, scale, maxPages)
}

func (p *remotePage) PrintToPDF(ctx context.Context, s engine.PrintSettings) ([]byte, engine.PrintInfo, error) {
	t := p.current()
	if t == nil {
		return nil, engine.PrintInfo{}, errNoPrint
	}
	return t.PrintToPDF(ctx, s)
}

func (p *remotePage) SavePage(ctx context.Context, opts engine.SaveOptions) (*engine.SavedPage, error) {
	t := p.current()
	if t == nil {
		return nil, errNoPrint
	}
	return t.SavePage(ctx, opts)
}
