package broker

// HTTP authentication prompts for a tab's requests (Net.Auth). A prompt
// lives only as long as what asked for it, by the browser's own
// records: the requesting document (and the frame parent it loads
// into), and for a top-level document fetch, as long as no newer one
// started. When one goes, the prompt's context ends (the UI closes the
// dialog) and a late challenge does not prompt at all. The tab cannot
// keep a prompt alive.

import (
	"context"

	"browser/netload"
)

// current reports whether r (of navigation generation gen) may still
// ask the user.
func (n *Net) current(r NetRequest, gen uint64) bool {
	if r.Client != 0 {
		if _, ok := n.Docs.Get(r.Client); !ok {
			return false
		}
	}
	if r.FrameParent != 0 {
		if _, ok := n.Docs.Get(r.FrameParent); !ok {
			return false
		}
	}
	if r.Dest == netload.DestDocument {
		n.mu.Lock()
		defer n.mu.Unlock()
		return gen == n.navGen
	}
	return true
}

func (n *Net) navSignal() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.navChanged == nil {
		n.navChanged = make(chan struct{})
	}
	return n.navChanged
}

// withAuth gives the fetch of r a prompter bound to r's lifetime.
func (n *Net) withAuth(ctx context.Context, r NetRequest, gen uint64) context.Context {
	if n.Auth == nil {
		return ctx
	}
	return netload.WithAuthPrompter(ctx, func(pctx context.Context, ap *netload.AuthPrompt) netload.AuthAnswer {
		pctx, cancel := context.WithCancel(pctx)
		defer cancel()
		// Signals first, then the check: a change after the check
		// closes one of them.
		removed, nav := n.Docs.removedSignal(), n.navSignal()
		if !n.current(r, gen) {
			return netload.AuthAnswer{}
		}
		go func() {
			for {
				select {
				case <-pctx.Done():
					return
				case <-removed:
				case <-nav:
				}
				removed, nav = n.Docs.removedSignal(), n.navSignal()
				if !n.current(r, gen) {
					cancel()
					return
				}
			}
		}()
		ans := n.Auth(pctx, ap)
		if pctx.Err() != nil || !n.current(r, gen) {
			return netload.AuthAnswer{} // answered too late: not used
		}
		return ans
	})
}
