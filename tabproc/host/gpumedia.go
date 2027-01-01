package host

import (
	"browser/engine"
	"browser/internal/androidenv"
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
	if engine.HWVideoAllowedForURL(global, perms, raw) {
		caps |= sandbox.VideoDecode | sandbox.VideoEncode
	}
	return sandbox.AvailableHardwareCaps(caps)
}

// reducedNoHardware: a tab process in the reduced Linux sandbox
// (Landlock and seccomp without namespaces, used where user namespaces
// are refused) never gets GPU or hardware video capabilities; the GPU
// and media helpers need the user's consent for that sandbox too
// (security-model.md). Its pages use the software paths. Android's
// reduced level is its only one and keeps its own rules.
func reducedNoHardware(req sandbox.Level) bool {
	return req == sandbox.Reduced && !androidenv.Active()
}

// HardwareCapsFor is the hardware policy a process for u would get at this
// tab's sandbox level (none in the reduced Linux sandbox).
func (t *Tab) HardwareCapsFor(u string) sandbox.Cap { return t.hardwareCaps(u) }

// hardwareCaps is HardwareCaps for this tab's sandbox level.
func (t *Tab) hardwareCaps(raw string) sandbox.Cap {
	if t.noHardware {
		return 0
	}
	return HardwareCaps(t.o.Profile, raw)
}

// AcceptHardwareNavigation is also used for redirects and history requests.
// A mismatch is refused before any document bytes reach the old process.
func (t *Tab) AcceptHardwareNavigation(u *url.URL, from *broker.Doc, opaque bool) bool {
	var required sandbox.Cap
	if !opaque {
		required = t.hardwareCaps(u.String())
	}
	if required == t.caps {
		return true
	}
	if t.o.OnPolicyNavigation != nil && t.policySwap.CompareAndSwap(false, true) {
		var opener *Opener
		if from != nil {
			o := t.withContext(*from)
			opener = &o
		}
		t.o.OnPolicyNavigation(u.String(), opener, opaque)
	}
	return false
}

// AcceptHardwareFrame admits a frame into this process only if its site
// has every hardware capability the process was started with: a strict
// process takes any frame; a GPU or media process only frames of sites
// the user allowed the same.
// Only network frames are judged: blob: and data: content was made by a
// document already admitted here.
func (t *Tab) AcceptHardwareFrame(u *url.URL) bool {
	if t.caps == 0 || u == nil || u.Scheme != "https" && u.Scheme != "http" {
		return true
	}
	return HardwareCaps(t.o.Profile, u.String())&t.caps == t.caps
}

// ResidentHardwareMismatch reports a loaded frame whose site no longer
// has every hardware capability of this process (a permission revoked
// after it loaded): the process must then be replaced, as a policy
// never narrows in place.
func (t *Tab) ResidentHardwareMismatch() bool {
	if t.caps == 0 {
		return false
	}
	top, _ := t.net.Docs.Top()
	var frames []*url.URL
	t.net.Docs.Find(func(d broker.Doc) bool {
		if d.ID != top.ID && d.URL != nil && len(frames) < 4096 {
			frames = append(frames, d.URL) // Find gives a copy
		}
		return false
	})
	for _, u := range frames {
		if !t.AcceptHardwareFrame(u) {
			return true
		}
	}
	return false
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
		media := !d.Sandbox && t.caps&(sandbox.VideoDecode|sandbox.VideoEncode) != 0 && engine.HWVideoAllowedForURL(global, perms, d.URL.String())
		current, live := t.net.Docs.Get(d.ID)
		latest, liveTop := t.net.Docs.Top()
		if !live || !liveTop || current.Origin != d.Origin || current.Sandbox != d.Sandbox || latest.ID != top.ID {
			r.Error("revoked hardware document")
			return
		}
		r.Reply(m.Kind, proto.EncodeHardwareDecision(gpu, media && t.caps&sandbox.VideoDecode != 0, media && t.caps&sandbox.VideoEncode != 0))
	}()
}

// CurrentHardwareRequirement uses browser-owned commit metadata for opaque pages.
func (t *Tab) CurrentHardwareRequirement() sandbox.Cap {
	if d, ok := t.net.Docs.Top(); ok && !d.Sandbox {
		return t.hardwareCaps(d.URL.String())
	}
	return 0
}

// NavigationURL preserves the inert source-view wrapper when replacing a process.
func (t *Tab) NavigationURL() string {
	if d, ok := t.net.Docs.Top(); ok {
		if d.ViewSource {
			return "view-source:" + d.URL.String()
		}
		return d.URL.String()
	}
	return ""
}
