package tab

import (
	"browser/engine"
	"browser/platform"
	"browser/tabproc/proto"
	"context"
	"strconv"
	"strings"
	"time"
)

func (t *tab) reportFeatures(p *engine.Page) {
	r := p.ReaderState()
	z, pdf := p.PDFZoom()
	w, h, touch := p.ResponsivePreview()
	t.setState(func(s *proto.State) {
		s.GPUContexts = uint8(min(max(gpuContextCount(), 0), 64))
		s.ReaderAvailable = r.Available
		s.ReaderActive = r.Active
		s.PDF = pdf
		s.PDFZoom = z
		s.PreviewW = w
		s.PreviewH = h
		s.PreviewTouch = touch
		s.LayoutPending = p.LayoutPending()
		s.TouchPan = p.TouchPanImmediate()
	})
}
func (t *tab) screenInfo() (platform.ScreenInfo, bool) {
	t.featureMu.Lock()
	defer t.featureMu.Unlock()
	return t.screen, t.screenOK
}
func (t *tab) screenMessage(b []byte) {
	var s proto.Screen
	if proto.DecodeFeature(b, &s) != nil {
		return
	}
	t.featureMu.Lock()
	t.screen, t.screenOK = s.Info, s.OK
	t.featureMu.Unlock()
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p != nil {
		p.ScreenChanged()
	}
}
func (t *tab) dragMessage(b []byte) {
	var e platform.DragEvent
	if proto.DecodeFeature(b, &e) != nil || e.Kind > platform.DragDrop || len(e.Files) > platform.MaxDragFiles {
		return
	}
	t.featureMu.Lock()
	if e.Kind == platform.DragDrop {
		e.Text = string(t.dragText)
	}
	t.dragText = nil
	t.featureMu.Unlock()
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p != nil {
		p.ExternalDrag(e)
	}
}
func (t *tab) dropFiles(handles []string) []engine.ChosenFile {
	if len(handles) != 1 {
		return nil
	}
	id, e := strconv.ParseUint(handles[0], 10, 64)
	if e != nil {
		return nil
	}
	return t.readFiles(proto.KDropFiles, proto.EncodeFeature(id))
}

type remoteSpell struct{ t *tab }

func (s remoteSpell) Generation() uint64 { return s.t.spellGen.Load() + 1 }
func (s remoteSpell) query(q proto.SpellQuery) proto.SpellResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, e := s.t.mux.Call(ctx, proto.KSpell, proto.EncodeFeature(q))
	var r proto.SpellResult
	if e != nil || proto.DecodeFeature(m.Payload, &r) != nil {
		return proto.SpellResult{}
	}
	return r
}
func (s remoteSpell) Misspelled(text, lang string) [][2]int {
	var out [][2]int
	for off := 0; off < len(text); {
		end := min(off+16000, len(text))
		for end < len(text) && end > off && text[end]&0xc0 == 0x80 {
			end--
		}
		if end < len(text) {
			if i := strings.LastIndexAny(text[off:end], " \n\t"); i >= 0 {
				end = off + i + 1
			}
		}
		r := s.query(proto.SpellQuery{Op: 1, Text: text[off:end], Lang: lang})
		for _, v := range r.Ranges {
			if v[0] >= 0 && v[1] > v[0] && v[1] <= end-off {
				out = append(out, [2]int{v[0] + off, v[1] + off})
			}
		}
		off = end
	}
	return out
}
func (s remoteSpell) Suggest(word, lang string, n int) []string {
	if len(word) > 256 {
		return nil
	}
	return s.query(proto.SpellQuery{Op: 2, Text: word, Lang: lang, Max: min(n, 16)}).Suggestions
}
func (s remoteSpell) SpellFieldFocused() { go s.query(proto.SpellQuery{Op: 3}) }
