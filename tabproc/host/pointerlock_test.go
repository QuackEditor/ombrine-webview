package host

import (
	"testing"
	"time"

	"browser/tabproc/proto"
)

// The UI hears a grant and an end in the order they happened: an end
// (a commit, the tab's exit) racing with a grant being published waits
// for it, and after the exit no grant is made.
func TestLockGrantEndOrder(t *testing.T) {
	tab := &Tab{}
	tab.act.last = time.Now()
	var order []bool
	in, release := make(chan struct{}), make(chan struct{})
	publish := func(on bool, _ string) {
		if on {
			close(in)
			<-release
		}
		order = append(order, on) // under the state's lock
	}
	refused := 0
	allowed := func() bool { return true }
	go tab.grant(&tab.pl, proto.PointerLock{On: true, Origin: "https://a.example"}, publish, allowed, func() {})
	<-in
	done := make(chan struct{})
	go func() {
		tab.pl.end(publish, true)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	<-done
	tab.act.mu.Lock()
	tab.act.last, tab.act.consumed = time.Now(), false
	tab.act.mu.Unlock()
	tab.grant(&tab.pl, proto.PointerLock{On: true, Origin: "https://a.example"}, publish, allowed, func() { refused++ })
	if len(order) != 2 || !order[0] || order[1] || refused != 1 {
		t.Fatalf("order %v, refused %d", order, refused)
	}
}

// A UI that refuses synchronously, from inside the callback, does not
// deadlock the tab; Wanted then says the grant is withdrawn.
func TestLockSyncRefusal(t *testing.T) {
	tab := &Tab{}
	tab.act.last = time.Now()
	done := make(chan struct{})
	go func() {
		tab.grant(&tab.pl, proto.PointerLock{On: true, Origin: "https://a.example"}, func(on bool, o string) {
			if on {
				tab.endedByBrowser(&tab.pl) // as SetPointerLockState(false)
			}
		}, func() bool { return true }, func() {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock")
	}
	if tab.PointerLockWanted("https://a.example") {
		t.Fatal("still wanted")
	}
}

// lockKinds runs a test for the pointer lock and for fullscreen.
var lockKinds = []struct {
	name  string
	state func(*Tab) *pointerLock
}{
	{"lock", func(t *Tab) *pointerLock { return &t.pl }},
	{"fullscreen", func(t *Tab) *pointerLock { return &t.fs }},
}

// Escape after a click but before the tab asks: the request the tab
// sends afterwards finds the click used up.
func TestEscapeBeforeRequest(t *testing.T) {
	for _, k := range lockKinds {
		t.Run(k.name, func(t *testing.T) {
			tab := &Tab{}
			tab.act.last = time.Now()
			tab.WithdrawPendingGrants(true)
			granted, refused := false, false
			tab.grant(k.state(tab), proto.PointerLock{On: true, Origin: "https://a.example"}, func(on bool, _ string) { granted = granted || on }, func() bool { return true }, func() { refused = true })
			if granted || !refused || tab.PointerLockWanted("https://a.example") || tab.FullscreenWanted("https://a.example") {
				t.Fatalf("granted %v, refused %v", granted, refused)
			}
		})
	}
}

// Escape while a grant is being checked (its activation already
// taken): the grant does not take effect.
func TestEscapeDuringGrant(t *testing.T) {
	for _, k := range lockKinds {
		t.Run(k.name, func(t *testing.T) {
			tab := &Tab{}
			tab.act.last = time.Now()
			grantHook = func() { tab.WithdrawPendingGrants(true) }
			defer func() { grantHook = nil }()
			granted, refused := false, false
			tab.grant(k.state(tab), proto.PointerLock{On: true, Origin: "https://a.example"}, func(on bool, _ string) { granted = granted || on }, func() bool { return true }, func() { refused = true })
			if granted || !refused || tab.PointerLockWanted("https://a.example") || tab.FullscreenWanted("https://a.example") {
				t.Fatalf("granted %v, refused %v", granted, refused)
			}
		})
	}
}
