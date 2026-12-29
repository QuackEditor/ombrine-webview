package ui

import (
	"testing"

	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
)

// A tab process's prompt: a stored decision answers without the bubble;
// otherwise the bubble's Allow or Block is stored in the profile and a
// dismissal stores nothing; notifications are shown only for an allowed
// origin.
func TestRemotePermission(t *testing.T) {
	prof, err := profile.Open(profile.Options{Dir: t.TempDir(), CacheBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer prof.Close()
	var prompts []engine.PermissionRequest
	var answer engine.PermissionDecision
	shown := 0
	p := &remotePage{cfg: engine.Config{Profile: prof,
		OnPermissionRequest: func(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
			prompts = append(prompts, r)
			decide(answer)
		},
		Notifier: fakeNotifier{shown: &shown},
	}}
	const site = "https://news.example"
	q := proto.PermRequest{Kind: proto.PermNotifications, Origin: site}
	never := make(chan struct{})

	answer = engine.PermissionDecision{Dismissed: true}
	if r := p.permission(q, never); !r.Dismissed || len(prompts) != 1 || prompts[0].TopOrigin != site || !prompts[0].Notifications {
		t.Fatalf("dismissed: %+v, prompts %+v", r, prompts)
	}
	if got := p.permState(site).Notifications; got != proto.DecisionAsk {
		t.Fatalf("a dismissal stored %d", got)
	}
	answer = engine.PermissionDecision{Allow: true}
	if r := p.permission(q, never); !r.Allow || len(prompts) != 2 {
		t.Fatalf("allowed: %+v", r)
	}
	if got := p.permState(site).Notifications; got != proto.DecisionAllow {
		t.Fatalf("stored %d, want allow", got)
	}
	if r := p.permission(q, never); !r.Allow || len(prompts) != 2 {
		t.Fatalf("a stored allow prompted again: %+v", r)
	}
	var events []uint8
	p.notify(proto.Notification{ID: 1, Origin: site, Title: "t"}, func(e uint8) { events = append(events, e) })
	p.notify(proto.Notification{ID: 2, Origin: "https://other.example", Title: "t"}, func(e uint8) { events = append(events, e) })
	if shown != 1 || len(events) != 1 || events[0] != proto.NotifyFailed {
		t.Fatalf("shown %d, events %v", shown, events)
	}

	cq := proto.PermRequest{Kind: proto.PermClipboardRead, Origin: site}
	answer = engine.PermissionDecision{}
	if r := p.permission(cq, never); r.Allow || r.Dismissed || p.permState(site).ClipboardRead != proto.DecisionBlock {
		t.Fatalf("blocked clipboard: %+v %+v", r, p.permState(site))
	}
}

type fakeNotifier struct{ shown *int }

func (n fakeNotifier) ShowNotification(engine.Notification, func(engine.NotificationEvent)) {
	*n.shown++
}
func (n fakeNotifier) CloseNotification(uint64) {}
