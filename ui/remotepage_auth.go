package ui

// HTTP authentication for a page in a tab process: the browser's loader
// meets the challenge (tabproc/host Options.OnAuth), so the prompt and
// the credentials stay in this process. The same abuse limits as an
// engine page (engine/httpauth.go): one dialog at a time, at most
// remoteAuthPerMinute a minute, and a server whose prompt the user
// cancelled stays quiet for remoteAuthQuiet.

import (
	"context"
	"sync"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/profile/vault"
)

const (
	remoteAuthPerMinute = 8
	remoteAuthQuiet     = 20 * time.Second
)

type remoteAuth struct {
	mu      sync.Mutex
	waiting int
	slot    chan struct{}
	recent  []time.Time
	quiet   map[string]time.Time
}

func (p *remotePage) onAuth(ctx context.Context, ap *netload.AuthPrompt) netload.AuthAnswer {
	a := &p.auth
	key := ap.Origin + "\x00" + ap.Realm
	if ap.Proxy {
		key = "proxy\x00" + key
	}
	now := time.Now()
	a.mu.Lock()
	if a.slot == nil {
		a.slot = make(chan struct{}, 1)
	}
	if until, ok := a.quiet[key]; ok && now.Before(until) {
		a.mu.Unlock()
		return netload.AuthAnswer{}
	}
	keep := a.recent[:0]
	for _, t := range a.recent {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	a.recent = keep
	if len(a.recent) >= remoteAuthPerMinute || a.waiting >= 4 {
		a.mu.Unlock()
		return netload.AuthAnswer{}
	}
	a.waiting++
	defer func() { a.mu.Lock(); a.waiting--; a.mu.Unlock() }()
	a.recent = append(a.recent, now)
	a.mu.Unlock()
	if p.cfg.OnAuthPrompt == nil {
		return netload.AuthAnswer{}
	}
	select {
	case a.slot <- struct{}{}:
	case <-ctx.Done():
		return netload.AuthAnswer{}
	case <-p.closedCh():
		return netload.AuthAnswer{}
	}
	defer func() { <-a.slot }()
	// Again after the wait: the user may have cancelled this server's
	// prompt meanwhile, or the request gone.
	a.mu.Lock()
	until, quiet := a.quiet[key]
	a.mu.Unlock()
	if quiet && time.Now().Before(until) || ctx.Err() != nil {
		return netload.AuthAnswer{}
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-p.closedCh():
			cancel()
		case <-cctx.Done():
		}
	}()
	req := engine.AuthRequest{AuthPrompt: *ap, Closed: cctx.Done()}
	v := p.cfg.Vault
	if ap.Proxy {
		v = nil
	}
	if v != nil {
		for _, m := range v.Matches(ap.Origin) {
			if m.Kind == vault.MatchExact && (ap.Username == "" || m.Username == ap.Username) {
				req.Username = m.Username
				if !ap.Failed {
					req.Password = m.Password
				}
				break
			}
		}
	}
	res := p.cfg.OnAuthPrompt(req)
	if !res.OK || ctx.Err() != nil {
		if ctx.Err() == nil {
			a.mu.Lock()
			if a.quiet == nil {
				a.quiet = map[string]time.Time{}
			}
			if len(a.quiet) < 64 {
				a.quiet[key] = time.Now().Add(remoteAuthQuiet)
			}
			a.mu.Unlock()
		}
		return netload.AuthAnswer{}
	}
	ans := netload.AuthAnswer{Username: res.Username, Password: res.Password, OK: true}
	if v != nil && res.Password != "" {
		origin, user, pass := ap.Origin, res.Username, res.Password
		var once sync.Once
		ans.Accepted = func() {
			once.Do(func() {
				if p.cfg.OnPasswordOffer == nil || p.cfg.Profile != nil && !p.cfg.Profile.Prefs().Get().OfferSavePasswords {
					return
				}
				kind, old := v.Classify(origin, user, pass)
				if kind != vault.OfferNone {
					p.cfg.OnPasswordOffer(engine.PasswordOffer{Origin: origin, Username: user, Password: pass, Update: kind == vault.OfferUpdate, OldUsername: old.Username})
				}
			})
		}
	}
	return ans
}

func (a *remoteAuth) userNavigated() { a.mu.Lock(); a.quiet = nil; a.mu.Unlock() }
