package ui

// Permissions of a page in a tab process (tabproc/host/perm.go checks the
// tab's claims first): the browser's prompt and notifications, and the
// profile's decisions, which only the browser stores.

import (
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/platform/location"
	"browser/profile"
	"browser/tabproc/proto"
)

var remotePermIDs atomic.Uint64

// remotePermIDBase keeps prompt IDs apart from in-process pages' (engine).
const remotePermIDBase = uint64(1)<<62 + 1<<57

// prefs holds the profile's permission decisions (a container's own).
func (p *remotePage) prefs() *profile.PrefStore {
	if p.cfg.Profile == nil {
		return nil
	}
	return p.cfg.Profile.PermissionPrefs()
}

func decisionOf(t profile.Toggle) uint8 {
	switch t {
	case profile.ToggleAllow:
		return proto.DecisionAllow
	case profile.ToggleBlock:
		return proto.DecisionBlock
	}
	return proto.DecisionAsk
}

// permissionsChanged: the user changed stored decisions; the tab gets
// its site's again.
func (p *remotePage) permissionsChanged(ps *profile.PrefStore) {
	prof := p.cfg.Profile
	if prof == nil {
		return
	}
	// A linked private window follows its regular profile's location
	// block (engine.LocationBlocked).
	reg := prof.RegularProfile()
	if ps != p.prefs() && ps != prof.Prefs() && (reg == nil || ps != reg.Prefs()) {
		return
	}
	if t := p.current(); t != nil {
		if t.CurrentHardwareRequirement() != t.HardwarePolicy() {
			p.navigate(t.NavigationURL(), nil, "")
			return
		}
		if t.ResidentHardwareMismatch() {
			// The top still qualifies but a loaded frame no longer does:
			// a new process with the same policy, where that frame is
			// refused (the old process keeps no frame of a site the user
			// took the permission from).
			u := t.NavigationURL()
			p.navMu.Lock()
			p.mu.Lock()
			p.policyURL = u
			p.mu.Unlock()
			p.restart(u, nil)
			p.navMu.Unlock()
			return
		}
		t.RefreshPermissions()
	}
}

// secureOrigin reports an origin of a potentially trustworthy URL: only
// those get permissions, as in the engine.
func secureOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && netload.IsPotentiallyTrustworthy(u)
}

// kindName is q's kind for the engine's embargo records.
func kindName(kind uint8) string {
	switch kind {
	case proto.PermNotifications:
		return engine.PermissionNotificationsKind
	case proto.PermClipboardRead:
		return engine.PermissionClipboardReadKind
	case proto.PermLocation:
		return engine.PermissionLocation
	}
	return ""
}

// permState: the profile's decisions for origin (host.Options.PermState);
// an embargo after dismissals reads as a block.
func (p *remotePage) permState(origin string) proto.PermState {
	ps := p.prefs()
	if ps == nil || !secureOrigin(origin) {
		return proto.PermState{}
	}
	d := func(kind uint8) uint8 {
		v := p.stored(ps, proto.PermRequest{Kind: kind, Origin: origin})
		if v == profile.ToggleDefault && engine.PermissionEmbargoed(ps, origin, kindName(kind)) {
			v = profile.ToggleBlock
		}
		return decisionOf(v)
	}
	return proto.PermState{Notifications: d(proto.PermNotifications), ClipboardRead: d(proto.PermClipboardRead), Location: d(proto.PermLocation),
		Camera: p.mediaDecision(ps, origin, engine.PermissionCamera), Microphone: p.mediaDecision(ps, origin, engine.PermissionMicrophone)}
}

// locationStored is the profile's location decision for origin; the
// "block every site" setting blocks it.
func (p *remotePage) locationStored(ps *profile.PrefStore, origin string) (v profile.Toggle, precise bool) {
	if engine.LocationBlocked(p.cfg.Profile) {
		return profile.ToggleBlock, false
	}
	return engine.LocationPermission(ps, origin)
}

// locationDecision: the profile's location decision for origin
// (host.Options.LocationDecision).
func (p *remotePage) locationDecision(origin string) (uint8, bool) {
	ps := p.prefs()
	if ps == nil {
		return proto.DecisionBlock, false
	}
	v, precise := p.locationStored(ps, origin)
	return decisionOf(v), precise
}

// coarsen makes an approximate position for origin, as for in-process
// pages (host.Options.Coarsen).
func (p *remotePage) coarsen(origin string, f location.Fix) (location.Fix, bool) {
	ps := p.prefs()
	if ps == nil {
		return location.Fix{}, false
	}
	return engine.ApproximateLocation(ps, origin, f)
}

// stored returns the profile's decision of q's kind.
func (p *remotePage) stored(ps *profile.PrefStore, q proto.PermRequest) profile.Toggle {
	switch q.Kind {
	case proto.PermNotifications:
		return engine.NotificationPermission(ps, q.Origin)
	case proto.PermClipboardRead:
		return engine.ClipboardReadDecision(ps, q.Origin)
	case proto.PermLocation:
		v, _ := p.locationStored(ps, q.Origin)
		return v
	}
	return profile.ToggleBlock
}

// permission prompts for q (host.Options.OnPermission): a stored decision
// answers at once; otherwise the browser's bubble asks, and Allow and
// Block are remembered, as for an in-process page. Location may also be
// allowed for the document only (not remembered), the only choice in a
// private profile.
func (p *remotePage) permission(q proto.PermRequest, cancel <-chan struct{}) proto.PermResult {
	ps := p.prefs()
	loc := q.Kind == proto.PermLocation
	private := p.cfg.Profile.Private()
	if ps == nil || p.cfg.OnPermissionRequest == nil || !secureOrigin(q.Origin) {
		return proto.PermResult{Dismissed: true}
	}
	switch p.stored(ps, q) {
	case profile.ToggleAllow:
		_, precise := p.locationStored(ps, q.Origin)
		return proto.PermResult{Allow: true, Precise: precise, Remember: true}
	case profile.ToggleBlock:
		return proto.PermResult{}
	}
	if engine.PermissionEmbargoed(ps, q.Origin, kindName(q.Kind)) {
		return proto.PermResult{}
	}
	if private && q.Kind == proto.PermNotifications {
		// As in the engine: never asked in a private profile, refused
		// after a human-like delay (no timing tell).
		select {
		case <-time.After(engine.NotificationPrivateDelay()):
		case <-cancel:
			return proto.PermResult{Dismissed: true}
		}
		return proto.PermResult{}
	}
	req := engine.PermissionRequest{
		ID: remotePermIDBase + remotePermIDs.Add(1), Origin: q.Origin, TopOrigin: q.Origin, Cancel: cancel,
		Notifications: q.Kind == proto.PermNotifications, ClipboardRead: q.Kind == proto.PermClipboardRead,
		Location: loc, CanRemember: loc && !private,
	}
	answer := make(chan engine.PermissionDecision, 1)
	var once sync.Once
	p.cfg.OnPermissionRequest(req, func(d engine.PermissionDecision) {
		once.Do(func() { answer <- d })
	})
	var d engine.PermissionDecision
	select {
	case d = <-answer:
	case <-cancel:
		return proto.PermResult{Dismissed: true}
	}
	if d.Dismissed {
		engine.RecordPermissionDismissal(ps, q.Origin, kindName(q.Kind))
		return proto.PermResult{Dismissed: true}
	}
	v := profile.ToggleBlock
	if d.Allow {
		v = profile.ToggleAllow
	}
	if loc {
		if !d.Remember || private {
			engine.ClearPermissionDismissals(ps, q.Origin, engine.PermissionLocation)
			return proto.PermResult{Allow: d.Allow, Precise: d.Precise}
		}
		engine.ClearPermissionDismissals(ps, q.Origin, engine.PermissionLocation)
		engine.SetLocationPermission(ps, q.Origin, v, d.Precise)
		return proto.PermResult{Allow: d.Allow, Precise: d.Precise, Remember: true}
	}
	switch q.Kind {
	case proto.PermNotifications:
		engine.SetNotificationPermission(ps, q.Origin, v)
	case proto.PermClipboardRead:
		engine.SetClipboardReadDecision(ps, q.Origin, v)
	}
	return proto.PermResult{Allow: d.Allow}
}

// notify shows a notification if the profile allows its origin
// (host.Options.OnNotify).
func (p *remotePage) notify(n proto.Notification, events func(uint8)) {
	ps := p.prefs()
	if ps == nil || p.cfg.Notifier == nil || !secureOrigin(n.Origin) || engine.NotificationPermission(ps, n.Origin) != profile.ToggleAllow {
		events(proto.NotifyFailed)
		return
	}
	p.cfg.Notifier.ShowNotification(engine.Notification{ID: n.ID, Origin: n.Origin, Title: n.Title, Body: n.Body, Tag: n.Tag,
		Lang: n.Lang, Dir: n.Dir, Silent: n.Silent, RequireInteraction: n.RequireInteraction},
		func(e engine.NotificationEvent) { events(uint8(e)) })
}

func (p *remotePage) notifyClose(id uint64) {
	if p.cfg.Notifier != nil {
		p.cfg.Notifier.CloseNotification(id)
	}
}
