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

// permRequest forwards a prompt the engine asks for: notifications and
// clipboard reading; other permissions are refused in tab processes for
// now.
func (t *tab) permRequest(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
	var kind uint8
	switch {
	case r.Notifications:
		kind = proto.PermNotifications
	case r.ClipboardRead:
		kind = proto.PermClipboardRead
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
		decide(engine.PermissionDecision{Allow: res.Allow, Dismissed: res.Dismissed})
	}()
}

// perms is the tab's copy of the committed site's decisions.
type perms struct {
	mu     sync.Mutex
	origin string // the seeded origin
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
	engine.ClearNotificationPermissions(nil, "")
	if t.perm.origin != "" {
		engine.SetClipboardReadDecision(nil, t.perm.origin, profile.ToggleDefault)
	}
	t.perm.origin = s.Origin
	if s.Origin == "" {
		return
	}
	engine.SetNotificationPermission(nil, s.Origin, toggle(s.Notifications))
	engine.SetClipboardReadDecision(nil, s.Origin, toggle(s.ClipboardRead))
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
