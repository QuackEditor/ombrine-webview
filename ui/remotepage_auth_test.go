package ui

import (
	"context"
	"testing"

	"browser/engine"
	"browser/netload"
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
