package ui

import (
	"browser/engine"
	"browser/platform"
	"browser/tabproc/host"
	"browser/tabproc/proto"
	"time"
)

type remoteMisc struct {
	q  proto.Misc
	fn func(proto.Misc)
	t  *host.Tab
}

func (p *remotePage) misc(q proto.Misc, fn func(proto.Misc)) {
	t := p.current()
	if t == nil {
		go fn(proto.Misc{Batch: engine.TranslateBatch{Err: "the page changed"}})
		return
	}
	q.Doc = t.MiscDoc()
	if q.Doc == 0 {
		go fn(proto.Misc{Batch: engine.TranslateBatch{Err: "the page changed"}})
		return
	}
	p.mu.Lock()
	if p.miscQueue == nil {
		p.miscQueue = make(chan remoteMisc, 32)
		go p.runMisc(p.miscQueue)
	}
	queue := p.miscQueue
	p.mu.Unlock()
	select {
	case queue <- remoteMisc{q, fn, t}:
	default:
		go fn(proto.Misc{Batch: engine.TranslateBatch{Err: "page request queue full"}})
	}
}
func (p *remotePage) runMisc(queue chan remoteMisc) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case job := <-queue:
			v := proto.Misc{}
			if job.q.Op == "apply" {
				v = p.applyMisc(job.t, job.q)
			} else {
				v = job.t.MiscCall(job.q)
			}
			if p.current() != job.t {
				v = proto.Misc{Batch: engine.TranslateBatch{Err: "the page changed"}}
			}
			job.fn(v)
		case <-timer.C:
			p.mu.Lock()
			closed := p.closed
			p.mu.Unlock()
			if closed {
				for {
					select {
					case job := <-queue:
						job.fn(proto.Misc{})
					default:
						return
					}
				}
			}
		}
	}
}
func (p *remotePage) SelectedText(n int, fn func(string)) {
	if fn == nil {
		return
	}
	if n <= 0 {
		n = proto.MaxSelectedText
	}
	p.misc(proto.Misc{Op: "selection", N: min(n, proto.MaxSelectedText)}, func(v proto.Misc) { fn(v.Text) })
}
func (p *remotePage) SendZoomWheel(e platform.WheelEvent, fn func(bool)) {
	p.misc(proto.Misc{Op: "wheel", Wheel: e}, func(v proto.Misc) {
		if fn != nil {
			fn(v.Flag)
		}
	})
}

func (p *remotePage) ContextInspect(id uint64, fn func(string)) {
	if fn == nil {
		return
	}
	m, ok := p.menu(id)
	if !ok {
		go fn("")
		return
	}
	p.misc(proto.Misc{Op: "inspect", ID: m.id}, func(v proto.Misc) {
		if _, live := p.menu(id); live {
			fn(engine.ScopedDOMRef(m.tab, v.Text))
		}
	})
}

func (p *remotePage) TranslateInfo(fn func(engine.TranslatePageInfo)) {
	if fn == nil {
		return
	}
	p.misc(proto.Misc{Op: "info"}, func(v proto.Misc) { fn(v.Info) })
}
func (p *remotePage) TranslateNext(d uint64, n, c int, fn func(engine.TranslateBatch)) {
	if fn == nil {
		return
	}
	p.misc(proto.Misc{Op: "next", Generation: d, N: n, Chars: c}, func(v proto.Misc) { fn(v.Batch) })
}
func (p *remotePage) TranslateApply(d uint64, tr map[int]string, f []int, fn func(engine.TranslateBatch)) {
	p.misc(proto.Misc{Op: "apply", Generation: d, Translations: tr, Failed: f}, func(v proto.Misc) {
		if fn != nil {
			fn(v.Batch)
		}
	})
}
func (p *remotePage) TranslateShow(d uint64, b bool) {
	p.misc(proto.Misc{Op: "show", Generation: d, Flag: b}, func(proto.Misc) {})
}
func (p *remotePage) TranslateStop(d uint64) {
	p.misc(proto.Misc{Op: "stop", Generation: d}, func(proto.Misc) {})
}
func (p *remotePage) TranslateRetry(d uint64) {
	p.misc(proto.Misc{Op: "retry", Generation: d}, func(proto.Misc) {})
}

// Mutation notifications retain the engine's debounce and extraction rules.
func (p *remotePage) TranslateWatch(d uint64, fn func()) {
	if t := p.current(); t != nil {
		t.SetTranslationWatch(d, fn)
	}
	p.misc(proto.Misc{Op: "watch", Generation: d, Flag: fn != nil}, func(proto.Misc) {})
}

// Provider results can expand relative to source. Split before encoding so each
// message remains below the wire budget, preserving the engine's output bound.
func (p *remotePage) applyMisc(t *host.Tab, q proto.Misc) proto.Misc {
	if len(q.Translations) > 200 || len(q.Failed) > 200 {
		return proto.Misc{Batch: engine.TranslateBatch{Err: "translation result too large"}}
	}
	tr := q.Translations
	q.Translations = map[int]string{}
	size := 0
	var last proto.Misc
	flush := func() bool {
		last = t.MiscCall(q)
		q.Translations = map[int]string{}
		q.Failed = nil
		size = 0
		return last.Batch.Err == ""
	}
	for id, s := range tr {
		if len(s) > 64256 {
			end := 64256
			for end > 0 && s[end]&0xc0 == 0x80 {
				end--
			}
			s = s[:end]
		}
		if size+len(s) > 64<<10 {
			if !flush() {
				return last
			}
		}
		q.Translations[id] = s
		size += len(s)
	}
	flush()
	return last
}
