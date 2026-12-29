package ui

import (
	"testing"

	"browser/engine"
	"browser/platform"
	"browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// The browser's capture prompt for a tab process: the devices it lists
// are the browser's, "Allow always" is stored for the site, a block
// stored answers without asking, and dismissals embargo it.
func TestRemoteCapturePrompt(t *testing.T) {
	prof, err := profile.Open(profile.Options{Dir: t.TempDir(), CacheBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer prof.Close()
	var reqs []engine.PermissionRequest
	var answer engine.PermissionDecision
	p := &remotePage{cfg: engine.Config{Profile: prof,
		OnPermissionRequest: func(r engine.PermissionRequest, decide func(engine.PermissionDecision)) {
			reqs = append(reqs, r)
			decide(answer)
		},
	}}
	const site = "https://meet.example"
	never := make(chan struct{})
	q := host.CapturePrompt{Origin: site, Camera: true, CanRemember: true,
		Cameras: []platform.DeviceInfo{{ID: "h1", Kind: platform.VideoInput, Label: "Cam"}}}
	answer = engine.PermissionDecision{Allow: true, Remember: true, Camera: "h1"}
	if c := p.capturePrompt(q, never); !c.Allow || c.Camera != "h1" || len(reqs) != 1 || reqs[0].Cameras[0].Label != "Cam" || !reqs[0].CanRemember {
		t.Fatalf("allow: %+v, %+v", c, reqs)
	}
	if cam, _ := p.captureDecision(site); cam != proto.DecisionAllow {
		t.Fatalf("stored %d", cam)
	}
	if st := p.permState(site); st.Camera != proto.DecisionAllow || st.Microphone != proto.DecisionAsk {
		t.Fatalf("state %+v", st)
	}

	engine.SetMediaPermission(prof.PermissionPrefs(), site, engine.PermissionCamera, profile.ToggleBlock)
	if c := p.capturePrompt(q, never); c.Allow || len(reqs) != 1 {
		t.Fatalf("a stored block prompted: %+v", c)
	}

	mq := host.CapturePrompt{Origin: site, Microphone: true, CanRemember: true,
		Microphones: []platform.DeviceInfo{{ID: "m1", Kind: platform.AudioInput, Label: "Mic"}}}
	answer = engine.PermissionDecision{Dismissed: true}
	for range 3 {
		p.capturePrompt(mq, never)
	}
	n := len(reqs)
	if c := p.capturePrompt(mq, never); c.Allow || len(reqs) != n {
		t.Fatalf("embargoed: %+v, %d prompts", c, len(reqs)-n)
	}
	if _, mic := p.captureDecision(site); mic != proto.DecisionBlock {
		t.Fatalf("an embargo reads %d", mic)
	}
	if c := p.capturePrompt(host.CapturePrompt{Origin: "http://meet.example", Camera: true}, never); c.Allow {
		t.Fatal("an insecure origin")
	}
}

// An empty choice is the default device (engine.PermissionDecision).
func TestDeviceOrDefault(t *testing.T) {
	l := []platform.DeviceInfo{{ID: "a"}, {ID: "b", Default: true}}
	for _, c := range []struct{ h, want string }{{"a", "a"}, {"", "b"}} {
		if got := deviceOrDefault(c.h, l); got != c.want {
			t.Errorf("%q: %q", c.h, got)
		}
	}
	if got := deviceOrDefault("", l[:1]); got != "a" {
		t.Errorf("first: %q", got)
	}
}
