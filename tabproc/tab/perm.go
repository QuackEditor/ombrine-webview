package tab

// Permission prompts and notifications go to the browser
// (host/perm.go), which decides; the engine here keeps its own logic for
// the page's behaviour, seeded with the committed site's stored
// decisions (KPermState).

import (
	"context"
	"sync"

	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
)

// permRequest forwards a prompt the engine asks for: notifications,
// clipboard reading and location; other permissions are refused in tab
// processes for now.
func (t *tab) permRequest(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
	var kind uint8
	switch {
	case r.Notifications:
		kind = proto.PermNotifications
	case r.ClipboardRead:
		kind = proto.PermClipboardRead
	case r.Location:
		kind = proto.PermLocation
	default:
		decide(engine.PermissionDecision{})
		return
	}
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-r.Cancel:
				cancel()
			case <-ctx.Done():
			}
		}()
		m, err := t.mux.Call(ctx, proto.KPermRequest, proto.PermRequest{Kind: kind, Origin: r.Origin}.Encode())
		if err != nil {
			decide(engine.PermissionDecision{Dismissed: true})
			return
		}
		res, err := proto.DecodePermResult(m.Payload)
		if err != nil {
			decide(engine.PermissionDecision{Dismissed: true})
			return
		}
		// For location: allowed for this document (Remember false), and
		// precise as far as the engine is concerned; the browser decides
		// what it sends.
		decide(engine.PermissionDecision{Allow: res.Allow, Dismissed: res.Dismissed, Precise: res.Precise})
	}()
}

// perms is the tab's copy of the committed site's decisions.
type perms struct {
	mu     sync.Mutex
	origin string          // the seeded origin
	state  proto.PermState // its decisions, as seeded
	notify map[uint64]func(engine.NotificationEvent)
}

func toggle(d uint8) profile.Toggle {
	switch d {
	case proto.DecisionAllow:
		return profile.ToggleAllow
	case proto.DecisionBlock:
		return profile.ToggleBlock
	}
	return profile.ToggleDefault
}

// permState replaces the stored decisions the engine sees (its store
// for pages without a profile) with the browser's for the committed site.
func (t *tab) permState(s proto.PermState) {
	t.perm.mu.Lock()
	defer t.perm.mu.Unlock()
	if s.Origin != "" && s.Origin == t.perm.origin {
		// The same site again (its decisions changed): set only what
		// changed, so a page's grants and watches are kept otherwise
		// (setting a default revokes).
		old := t.perm.state
		t.perm.state = s
		if s.Notifications != old.Notifications {
			engine.SetNotificationPermission(nil, s.Origin, toggle(s.Notifications))
		}
		if s.ClipboardRead != old.ClipboardRead {
			engine.SetClipboardReadDecision(nil, s.Origin, toggle(s.ClipboardRead))
		}
		if s.Location != old.Location {
			engine.SetLocationPermission(nil, s.Origin, toggle(s.Location), true)
		}
		return
	}
	engine.ClearNotificationPermissions(nil, "")
	if t.perm.origin != "" {
		engine.SetClipboardReadDecision(nil, t.perm.origin, profile.ToggleDefault)
		engine.SetLocationPermission(nil, t.perm.origin, profile.ToggleDefault, false)
	}
	t.perm.origin, t.perm.state = s.Origin, s
	if s.Origin == "" {
		return
	}
	engine.SetNotificationPermission(nil, s.Origin, toggle(s.Notifications))
	engine.SetClipboardReadDecision(nil, s.Origin, toggle(s.ClipboardRead))
	// Precise for the engine: the browser coarsens an approximate grant.
	engine.SetLocationPermission(nil, s.Origin, toggle(s.Location), true)
}

// notifier shows the page's notifications through the browser.
type notifier struct{ t *tab }

func (n notifier) ShowNotification(nt engine.Notification, events func(engine.NotificationEvent)) {
	p := &n.t.perm
	p.mu.Lock()
	if p.notify == nil {
		p.notify = map[uint64]func(engine.NotificationEvent){}
	}
	p.notify[nt.ID] = events
	p.mu.Unlock()
	n.t.mux.Notify(proto.KNotify, proto.Notification{ID: nt.ID, Origin: nt.Origin, Title: nt.Title, Body: nt.Body, Tag: nt.Tag,
		Lang: nt.Lang, Dir: nt.Dir, Silent: nt.Silent, RequireInteraction: nt.RequireInteraction}.Encode())
}

func (n notifier) CloseNotification(id uint64) {
	p := &n.t.perm
	p.mu.Lock()
	delete(p.notify, id)
	p.mu.Unlock()
	n.t.mux.Notify(proto.KNotifyClose, proto.EncodeID(id))
}

// notifyEvent passes the browser's event to the engine.
func (t *tab) notifyEvent(e proto.NotifyEvent) {
	t.perm.mu.Lock()
	f := t.perm.notify[e.ID]
	if e.Event == proto.NotifyClosed || e.Event == proto.NotifyFailed {
		delete(t.perm.notify, e.ID)
	}
	t.perm.mu.Unlock()
	if f != nil {
		f(engine.NotificationEvent(e.Event)) // the same numbering
	}
}
