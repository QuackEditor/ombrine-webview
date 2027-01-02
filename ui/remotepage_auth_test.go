package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/profile/vault"
)

// A cancelled prompt keeps its server quiet for a while, and a tab gets
// at most remoteAuthPerMinute prompts a minute.
func TestRemoteAuthLimits(t *testing.T) {
	asked := 0
	ok := false
	p := &remotePage{cfg: engine.Config{OnAuthPrompt: func(engine.AuthRequest) engine.AuthResult {
		asked++
		return engine.AuthResult{Username: "u", Password: "p", OK: ok}
	}}}
	ap := &netload.AuthPrompt{Origin: "https://a.example", Realm: "r"}
	if p.onAuth(context.Background(), ap).OK || asked != 1 {
		t.Fatal("first prompt")
	}
	if p.onAuth(context.Background(), ap); asked != 1 {
		t.Fatal("asked again right after a cancel")
	}
	ok = true
	for i := range 20 {
		ap := &netload.AuthPrompt{Origin: "https://a.example", Realm: string(rune('a' + i))}
		p.onAuth(context.Background(), ap)
	}
	if asked != remoteAuthPerMinute {
		t.Fatalf("%d prompts in a minute", asked)
	}
}

// A request waiting behind a prompt the user then cancels does not
// prompt for that server right after.
func TestRemoteAuthQueuedAfterCancel(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	p := &remotePage{cfg: engine.Config{OnAuthPrompt: func(engine.AuthRequest) engine.AuthResult {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return engine.AuthResult{}
	}}}
	ap := &netload.AuthPrompt{Origin: "https://example.test", Realm: "same"}
	done1, done2 := make(chan struct{}), make(chan struct{})
	go func() { defer close(done1); p.onAuth(context.Background(), ap) }()
	<-entered
	go func() { defer close(done2); p.onAuth(context.Background(), ap) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p.auth.mu.Lock()
		queued := len(p.auth.recent) == 2
		p.auth.mu.Unlock()
		if queued {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the second request did not queue")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-done1
	<-done2
	if calls.Load() != 1 {
		t.Fatalf("%d prompts", calls.Load())
	}
}

func TestRemoteAuthVaultAndNavigation(t *testing.T) {
	v := vault.OpenMemory(vault.Options{})
	defer v.Close()
	v.SaveLogin("https://example.test", "alice", "old", false)
	offers := 0
	p := &remotePage{cfg: engine.Config{Vault: v, OnAuthPrompt: func(r engine.AuthRequest) engine.AuthResult {
		if r.Username != "alice" || r.Password != "old" {
			t.Errorf("prefill %+v", r)
		}
		return engine.AuthResult{Username: "alice", Password: "new", OK: true}
	}, OnPasswordOffer: func(o engine.PasswordOffer) {
		offers++
		if !o.Update || o.Origin != "https://example.test" {
			t.Errorf("offer %+v", o)
		}
	}}}
	a := p.onAuth(context.Background(), &netload.AuthPrompt{Origin: "https://example.test"})
	if !a.OK || offers != 0 || a.Accepted == nil {
		t.Fatal("acceptance callback")
	}
	a.Accepted()
	a.Accepted()
	if offers != 1 {
		t.Fatal("offer not once")
	}
	p.auth.quiet = map[string]time.Time{"x": time.Now().Add(time.Hour)}
	p.auth.userNavigated()
	if len(p.auth.quiet) != 0 {
		t.Fatal("quiet period retained")
	}
}
