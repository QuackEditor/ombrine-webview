package ui

// Permissions of a page in a tab process (tabproc/host/perm.go checks the
// tab's claims first): the browser's prompt and notifications, and the
// profile's decisions, which only the browser stores.

import (
	"sync"
	"sync/atomic"

	"browser/engine"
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

// permState: the profile's decisions for origin (host.Options.PermState).
func (p *remotePage) permState(origin string) proto.PermState {
	ps := p.prefs()
	if ps == nil {
		return proto.PermState{}
	}
	return proto.PermState{
		Notifications: decisionOf(engine.NotificationPermission(ps, origin)),
		ClipboardRead: decisionOf(engine.ClipboardReadDecision(ps, origin)),
	}
}

// stored returns the profile's decision of q's kind.
func (p *remotePage) stored(ps *profile.PrefStore, q proto.PermRequest) profile.Toggle {
	switch q.Kind {
	case proto.PermNotifications:
		return engine.NotificationPermission(ps, q.Origin)
	case proto.PermClipboardRead:
		return engine.ClipboardReadDecision(ps, q.Origin)
	}
	return profile.ToggleBlock
}

// permission prompts for q (host.Options.OnPermission): a stored decision
// answers at once; otherwise the browser's bubble asks, and Allow and
// Block are remembered, as for an in-process page.
func (p *remotePage) permission(q proto.PermRequest, cancel <-chan struct{}) proto.PermResult {
	ps := p.prefs()
	if ps == nil || p.cfg.OnPermissionRequest == nil || p.cfg.Profile.Private() {
		return proto.PermResult{Dismissed: true}
	}
	switch p.stored(ps, q) {
	case profile.ToggleAllow:
		return proto.PermResult{Allow: true}
	case profile.ToggleBlock:
		return proto.PermResult{}
	}
	req := engine.PermissionRequest{
		ID: remotePermIDBase + remotePermIDs.Add(1), Origin: q.Origin, TopOrigin: q.Origin, Cancel: cancel,
		Notifications: q.Kind == proto.PermNotifications, ClipboardRead: q.Kind == proto.PermClipboardRead,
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
		return proto.PermResult{Dismissed: true}
	}
	v := profile.ToggleBlock
	if d.Allow {
		v = profile.ToggleAllow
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
	if ps == nil || p.cfg.Notifier == nil || engine.NotificationPermission(ps, n.Origin) != profile.ToggleAllow {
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
