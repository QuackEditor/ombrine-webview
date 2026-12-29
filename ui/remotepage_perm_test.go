package ui

import (
	"testing"
	"time"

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

// Three dismissals embargo the prompt, as in the engine, and the tab
// sees a block; insecure origins never prompt nor show notifications;
// location may be allowed for the document only or remembered.
func TestRemotePermissionEmbargoAndLocation(t *testing.T) {
	prof, err := profile.Open(profile.Options{Dir: t.TempDir(), CacheBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer prof.Close()
	prompts := 0
	var answer engine.PermissionDecision
	shown := 0
	p := &remotePage{cfg: engine.Config{Profile: prof,
		OnPermissionRequest: func(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
			prompts++
			decide(answer)
		},
		Notifier: fakeNotifier{shown: &shown},
	}}
	const site = "https://news.example"
	never := make(chan struct{})
	q := proto.PermRequest{Kind: proto.PermClipboardRead, Origin: site}
	answer = engine.PermissionDecision{Dismissed: true}
	for range 3 {
		p.permission(q, never)
	}
	if r := p.permission(q, never); r.Allow || r.Dismissed || prompts != 3 {
		t.Fatalf("embargoed: %+v after %d prompts", r, prompts)
	}
	if got := p.permState(site).ClipboardRead; got != proto.DecisionBlock {
		t.Fatalf("an embargo reads %d, want block", got)
	}

	const insecure = "http://news.example"
	if r := p.permission(proto.PermRequest{Kind: proto.PermNotifications, Origin: insecure}, never); r.Allow || prompts != 3 {
		t.Fatalf("insecure origin: %+v, %d prompts", r, prompts)
	}
	engine.SetNotificationPermission(prof.PermissionPrefs(), insecure, profile.ToggleAllow)
	failed := false
	p.notify(proto.Notification{ID: 1, Origin: insecure, Title: "t"}, func(e uint8) { failed = e == proto.NotifyFailed })
	if shown != 0 || !failed {
		t.Fatalf("an insecure origin's notification was shown")
	}

	lq := proto.PermRequest{Kind: proto.PermLocation, Origin: site}
	answer = engine.PermissionDecision{Allow: true, Precise: false}
	if r := p.permission(lq, never); !r.Allow || r.Remember || p.permState(site).Location != proto.DecisionAsk {
		t.Fatalf("location for the document: %+v %+v", r, p.permState(site))
	}
	answer = engine.PermissionDecision{Allow: true, Precise: true, Remember: true}
	if r := p.permission(lq, never); !r.Allow || !r.Remember || !r.Precise {
		t.Fatalf("remembered location: %+v", r)
	}
	if d, precise := p.locationDecision(site); d != proto.DecisionAllow || !precise {
		t.Fatalf("stored location %d precise=%v", d, precise)
	}
}

// A private profile: notifications are refused without asking, after
// the engine's delay; clipboard reading is asked.
func TestRemotePermissionPrivate(t *testing.T) {
	prof := profile.OpenPrivate(profile.Prefs{}, nil)
	defer prof.Close()
	prompts := 0
	p := &remotePage{cfg: engine.Config{Profile: prof,
		OnPermissionRequest: func(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
			prompts++
			decide(engine.PermissionDecision{Allow: true})
		},
	}}
	never := make(chan struct{})
	start := time.Now()
	if r := p.permission(proto.PermRequest{Kind: proto.PermNotifications, Origin: "https://a.example"}, never); r.Allow || r.Dismissed || prompts != 0 {
		t.Fatalf("private notifications: %+v, %d prompts", r, prompts)
	}
	if time.Since(start) < engine.NotificationPrivateDelay() {
		t.Fatal("refused at once")
	}
	if r := p.permission(proto.PermRequest{Kind: proto.PermClipboardRead, Origin: "https://a.example"}, never); !r.Allow || prompts != 1 {
		t.Fatalf("private clipboard: %+v, %d prompts", r, prompts)
	}
}

// Changing a stored decision tells the watchers of the store.
func TestWatchPermissions(t *testing.T) {
	prof, err := profile.Open(profile.Options{Dir: t.TempDir(), CacheBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer prof.Close()
	got := make(chan *profile.PrefStore, 4)
	stop := engine.WatchPermissions(func(ps *profile.PrefStore) { got <- ps })
	defer stop()
	engine.SetNotificationPermission(prof.PermissionPrefs(), "https://a.example", profile.ToggleBlock)
	select {
	case ps := <-got:
		if ps != prof.PermissionPrefs() {
			t.Fatal("another store")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not told")
	}
}
