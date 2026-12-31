package host

import (
	"browser/engine"
	"browser/platform/sandbox"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"net/url"
	"time"
)

// HardwareCaps is computed only from browser-owned profile preferences
// and the navigation URL, never from a child's permission reports.
func HardwareCaps(p *profile.Profile, raw string) sandbox.Cap {
	if !tabNativeHardware() {
		return 0
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return 0
	}
	var global, perms *profile.PrefStore
	if p != nil {
		global = p.Prefs()
		perms = p.PermissionPrefs()
	}
	var caps sandbox.Cap
	mode := engine.EffectiveGPUMode(global)
	if mode == engine.GPUModeAll || mode == engine.GPUModeAsk && engine.GPUPermission(perms, profile.SiteKey(u)) == profile.ToggleAllow {
		caps |= sandbox.GPU
	}
	if v, _ := engine.HWVideoEnvOverride(); v != "off" && engine.HWVideoAllowedForURL(global, perms, raw) {
		caps |= sandbox.VideoDecode | sandbox.VideoEncode
	}
	return caps
}

// AcceptHardwareNavigation is also used for redirects and history requests.
// A mismatch is refused before any document bytes reach the old process.
func (t *Tab) AcceptHardwareNavigation(u *url.URL, from *broker.Doc) bool {
	if HardwareCaps(t.o.Profile, u.String()) == t.caps {
		return true
	}
	if t.o.OnPolicyNavigation != nil && t.policySwap.CompareAndSwap(false, true) {
		var opener *Opener
		if from != nil {
			o := t.withContext(*from)
			opener = &o
		}
		t.o.OnPolicyNavigation(u.String(), opener)
	}
	return false
}

// AcceptHardwareFrame admits a frame into this process only if its site
// has every hardware capability the process was started with: a strict
// process takes any frame; a GPU or media process only frames of sites
// the user allowed the same.
func (t *Tab) AcceptHardwareFrame(u *url.URL) bool {
	return t.caps == 0 || HardwareCaps(t.o.Profile, u.String())&t.caps == t.caps
}

// HardwarePolicy is fixed for the lifetime of this process.
func (t *Tab) HardwarePolicy() sandbox.Cap { return t.caps }

// hardwarePolicy resolves a document through browser records. The mux worker
// only checks fixed-size input and admits one bounded preferences job.
func (t *Tab) hardwarePolicy(m wire.Msg, r wire.Responder) {
	id, err := proto.DecodeHardwarePolicy(m.Payload)
	if err != nil {
		r.Error("invalid hardware request")
		return
	}
	d, ok := t.net.Docs.Get(broker.DocID(id))
	top, hasTop := t.net.Docs.Top()
	if !ok || !hasTop {
		r.Error("revoked hardware document")
		return
	}
	t.hardwareMu.Lock()
	now := time.Now()
	if now.Sub(t.hardwareAt) >= time.Second {
		t.hardwareAt = now
		t.hardwareN = 0
	}
	allowed := t.hardwareN < 128
	if allowed {
		t.hardwareN++
	}
	t.hardwareMu.Unlock()
	if !allowed || !t.hardwareBusy.CompareAndSwap(false, true) {
		r.Error("hardware policy busy")
		return
	}
	go func() {
		defer t.hardwareBusy.Store(false)
		var global, perms *profile.PrefStore
		if t.o.Profile != nil {
			global = t.o.Profile.Prefs()
			perms = t.o.Profile.PermissionPrefs()
		}
		mode := engine.EffectiveGPUMode(global)
		gpu := t.caps&sandbox.GPU != 0 && !d.Sandbox && (mode == engine.GPUModeAll || mode == engine.GPUModeAsk && profile.SiteKey(d.URL) == profile.SiteKey(top.URL) && engine.GPUPermission(perms, profile.SiteKey(top.URL)) == profile.ToggleAllow)
		media := t.caps&(sandbox.VideoDecode|sandbox.VideoEncode) != 0 && engine.HWVideoAllowedForURL(global, perms, d.URL.String())
		current, live := t.net.Docs.Get(d.ID)
		latest, liveTop := t.net.Docs.Top()
		if !live || !liveTop || current.Origin != d.Origin || latest.ID != top.ID {
			r.Error("revoked hardware document")
			return
		}
		r.Reply(m.Kind, proto.EncodeHardwareDecision(gpu, media, media))
	}()
}
