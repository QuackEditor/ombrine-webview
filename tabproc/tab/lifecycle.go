package tab

import (
	"browser/dom"
	"browser/engine"
	"browser/internal/gctune"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"time"
)

func (t *tab) lifecycle(m wire.Msg, r wire.Responder) {
	if len(m.Payload) != 0 {
		r.Error("invalid lifecycle request")
		return
	}
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p == nil {
		r.Error("no page")
		return
	}
	switch m.Kind {
	case proto.KLifecycle:
		pressure := gctune.HeapOver(.85)
		if limit := dom.ProcessBudgetLimit(); limit > 0 && float64(dom.ProcessBudgetUsage()) > .85*float64(limit) {
			pressure = true
		}
		r.Reply(m.Kind, (proto.Lifecycle{Pressure: pressure, HardLimit: gctune.OverHardLimit(), Busy: min(p.Busy(), 24*time.Hour), Weight: min(max(0, p.MemoryWeight()), 1<<44), MayPrompt: p.MayPromptOnClose()}).Encode())
	case proto.KConfirmClose:
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			p.Do(ctx, func(*engine.Doc) {
				p.ConfirmClose(func(ok bool) {
					b := byte(0)
					if ok {
						b = 1
					}
					r.Reply(m.Kind, []byte{b})
				})
			})
		}()
	case proto.KStopScript, proto.KStopOOM:
		// These methods are goroutine-safe; never post the interrupt to the loop.
		if m.Kind == proto.KStopScript {
			p.StopScript()
		} else {
			p.StopOutOfMemory()
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if p.Do(ctx, func(*engine.Doc) {}) {
				r.Reply(m.Kind, nil)
			}
		}()
	case proto.KDiscard:
		t.discard(p, m, r)
	}
}
