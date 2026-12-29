package engine

// Stored permission decisions for pages outside this process (tab
// processes: ui/remotepage_perm.go keeps them in the browser and tells
// the tab).

import (
	"sync"
	"time"

	"browser/profile"
)

var permWatch struct {
	mu   sync.Mutex
	next int
	fns  map[int]func(*profile.PrefStore)
}

// WatchPermissions calls f, on its own goroutine, after a stored
// permission decision of a store changes (notifications, clipboard
// reading, location, camera, microphone, the location block); stop ends
// it.
func WatchPermissions(f func(ps *profile.PrefStore)) (stop func()) {
	permWatch.mu.Lock()
	defer permWatch.mu.Unlock()
	if permWatch.fns == nil {
		permWatch.fns = map[int]func(*profile.PrefStore){}
	}
	permWatch.next++
	id := permWatch.next
	permWatch.fns[id] = f
	return func() {
		permWatch.mu.Lock()
		delete(permWatch.fns, id)
		permWatch.mu.Unlock()
	}
}

func permissionsChanged(ps *profile.PrefStore) {
	if ps == nil {
		return // the in-memory store of pages without a profile
	}
	permWatch.mu.Lock()
	defer permWatch.mu.Unlock()
	for _, f := range permWatch.fns {
		go f(ps)
	}
}

// Permission kinds of PermissionEmbargoed and RecordPermissionDismissal.
const (
	PermissionNotificationsKind = "notifications"
	PermissionClipboardReadKind = "clipboard-read"
)

// PermissionEmbargoed reports whether origin's prompts of kind
// (PermissionNotificationsKind, PermissionClipboardReadKind,
// PermissionLocation) are embargoed after repeated dismissals.
func PermissionEmbargoed(ps *profile.PrefStore, origin, kind string) bool {
	o := canonPermOrigin(origin)
	if o == "" {
		return false
	}
	now := permNow().Unix()
	switch kind {
	case PermissionNotificationsKind:
		return readNotifPerm(ps, o).Until > now
	case PermissionClipboardReadKind:
		clipPermStore.mu.Lock()
		defer clipPermStore.mu.Unlock()
		return loadClipPermLocked(ps).Origins[o].Until > now
	case PermissionLocation, PermissionCamera, PermissionMicrophone:
		return embargoed(ps, o, kind)
	}
	return false
}

// RecordPermissionDismissal counts a prompt of kind the user dismissed,
// as for pages in this process: the third starts an embargo.
func RecordPermissionDismissal(ps *profile.PrefStore, origin, kind string) {
	o := canonPermOrigin(origin)
	if o == "" {
		return
	}
	bump := func(dismissals *int, until *int64) {
		now := permNow()
		if *until != 0 && *until <= now.Unix() {
			*dismissals, *until = 0, 0 // an expired embargo starts over
		}
		*dismissals++
		if *dismissals >= embargoDismissals {
			*dismissals = embargoDismissals
			*until = now.Add(embargoDuration).Unix()
		}
	}
	switch kind {
	case PermissionNotificationsKind:
		_ = updateNotifPerm(ps, o, func(r *notifPermRecord) { bump(&r.Dismissals, &r.Until) })
	case PermissionClipboardReadKind:
		updateClipPerm(ps, o, func(r *clipPermRecord) { bump(&r.Dismissals, &r.Until) })
	case PermissionLocation, PermissionCamera, PermissionMicrophone:
		recordDismissal(ps, o, kind)
		permissionsChanged(ps)
	}
}

// NotificationPrivateDelay is how long a private profile's notification
// request waits before it is denied, as in this process.
func NotificationPrivateDelay() time.Duration { return notifPrivateDelay }

// ClearPermissionDismissals forgets origin's dismissals of kind after
// the user chose (location, camera, microphone; the other kinds'
// setters already do).
func ClearPermissionDismissals(ps *profile.PrefStore, origin, kind string) {
	if o := canonPermOrigin(origin); o != "" && (kind == PermissionLocation || kind == PermissionCamera || kind == PermissionMicrophone) {
		clearDismissals(ps, o, kind)
	}
}
