package mpris

import (
	"context"
	"math"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"browser/platform/internal/dbus"
	"browser/platform/internal/dbus/dbustest"
	"browser/platform/osmedia"
)

type actionCall struct {
	action string
	seek   float64
}

func startPlayer(t *testing.T) (*Player, *dbustest.Bus, *dbustest.Peer, chan actionCall) {
	t.Helper()
	bus := dbustest.New(t)
	bus.Handle("org.freedesktop.DBus", "RequestName", func(p *dbustest.Peer, m *dbus.Message) { p.Reply(m, "u", uint32(1)) })
	bus.Handle("org.freedesktop.DBus", "ReleaseName", func(p *dbustest.Peer, m *dbus.Message) { p.Reply(m, "u", uint32(1)) })
	pl := newPlayer(func(ctx context.Context) (*dbus.Conn, error) { return dbus.Dial(ctx, bus.Addr, nil) })
	t.Cleanup(func() { pl.Close() })
	acts := make(chan actionCall, 16)
	pl.SetMediaActionHandler(func(a string, seek float64) { acts <- actionCall{a, seek} })
	pl.SetMediaSession(osmedia.Session{Title: "Song\x00 one", Artist: "Band", State: "playing",
		Actions:  []string{"play", "pause", "seekto", "nexttrack"},
		Duration: 200, Position: 50, Rate: 1, HasPosition: true})
	peer, err := bus.WaitPeer(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	waitCall(t, bus, "RequestName")
	return pl, bus, peer, acts
}

func waitCall(t *testing.T, bus *dbustest.Bus, member string) *dbus.Message {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for _, m := range bus.Calls() {
			if m.Member == member {
				return m
			}
		}
	}
	t.Fatalf("no %s call", member)
	return nil
}

func getAll(t *testing.T, peer *dbustest.Peer, iface string) map[string]any {
	t.Helper()
	r, err := peer.Call(objPath, propsIface, "GetAll", "s", iface)
	if err != nil || r.Type != dbus.TypeMethodReturn || len(r.Body) != 1 {
		t.Fatalf("GetAll %s: %v %+v", iface, err, r)
	}
	out := map[string]any{}
	entries, _ := r.Body[0].([]dbus.DictEntry)
	for _, e := range entries {
		k, _ := e.Key.(string)
		v, _ := e.Value.(dbus.Variant)
		out[k] = v.Value
	}
	return out
}

func wantAction(t *testing.T, acts chan actionCall, want string) actionCall {
	t.Helper()
	select {
	case a := <-acts:
		if a.action != want {
			t.Fatalf("action %q, want %q", a.action, want)
		}
		return a
	case <-time.After(5 * time.Second):
		t.Fatalf("no %q action", want)
	}
	return actionCall{}
}

func noAction(t *testing.T, acts chan actionCall) {
	t.Helper()
	select {
	case a := <-acts:
		t.Fatalf("unexpected action %+v", a)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestPlayer(t *testing.T) {
	pl, bus, peer, acts := startPlayer(t)
	if m := waitCall(t, bus, "RequestName"); len(m.Body) != 2 || !strings.HasPrefix(m.Body[0].(string), "org.mpris.MediaPlayer2.ombrine.instance") {
		t.Fatalf("RequestName %+v", m.Body)
	}

	root := getAll(t, peer, rootIface)
	if root["CanRaise"] != true || root["Identity"] == "" {
		t.Errorf("root properties %v", root)
	}
	props := getAll(t, peer, playerIface)
	if props["PlaybackStatus"] != "Playing" || props["CanGoNext"] != true || props["CanGoPrevious"] != false || props["CanSeek"] != true {
		t.Errorf("player properties %v", props)
	}
	if pos, _ := props["Position"].(int64); pos < 50e6 || pos > 52e6 {
		t.Errorf("position %v", props["Position"])
	}
	meta := map[string]any{}
	if entries, ok := props["Metadata"].([]dbus.DictEntry); ok {
		for _, e := range entries {
			meta[e.Key.(string)] = e.Value.(dbus.Variant).Value
		}
	}
	if meta["xesam:title"] != "Song one" || meta["mpris:length"] != int64(200e6) {
		t.Errorf("metadata %v", meta)
	}
	track, _ := meta["mpris:trackid"].(dbus.ObjectPath)

	call := func(iface, member string, sig dbus.Signature, body ...any) *dbus.Message {
		t.Helper()
		r, err := peer.Call(objPath, iface, member, sig, body...)
		if err != nil {
			t.Fatalf("%s: %v", member, err)
		}
		return r
	}
	call(playerIface, "PlayPause", "")
	wantAction(t, acts, "pause")
	call(playerIface, "Next", "")
	wantAction(t, acts, "nexttrack")
	call(playerIface, "Previous", "") // not offered
	noAction(t, acts)
	call(rootIface, "Raise", "")
	wantAction(t, acts, "focus")
	call(playerIface, "Seek", "x", int64(10e6))
	if a := wantAction(t, acts, "seekto"); a.seek < 60 || a.seek > 62 {
		t.Errorf("seek to %v", a.seek)
	}
	call(playerIface, "Seek", "x", int64(-1e15)) // clamped at 0
	if a := wantAction(t, acts, "seekto"); a.seek != 0 {
		t.Errorf("seek to %v", a.seek)
	}
	call(playerIface, "SetPosition", "ox", track, int64(120e6))
	if a := wantAction(t, acts, "seekto"); a.seek != 120 {
		t.Errorf("set position %v", a.seek)
	}
	call(playerIface, "SetPosition", "ox", dbus.ObjectPath("/org/ombrine/track/999"), int64(5e6)) // another track
	call(playerIface, "SetPosition", "ox", track, int64(500e6))                                   // past the end
	noAction(t, acts)

	// Bad arguments are errors, never actions.
	for _, r := range []*dbus.Message{
		call(playerIface, "Seek", "s", "x"),
		call(playerIface, "SetPosition", "x", int64(1)),
		call(propsIface, "Get", "s", playerIface),
		call(propsIface, "Get", "ss", playerIface, "Nope"),
		call(propsIface, "Set", "ssv", playerIface, "Volume", dbus.Variant{Sig: "d", Value: 0.5}),
		call(playerIface, "OpenUri", "s", "file:///etc/passwd"),
	} {
		if r.Type != dbus.TypeError {
			t.Errorf("want an error, got %+v", r)
		}
	}
	noAction(t, acts)

	// A new state is visible; the controls go away with the session.
	pl.SetMediaSession(osmedia.Session{Title: "Song one", Artist: "Band", State: "paused", Actions: []string{"play"}})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if getAll(t, peer, playerIface)["PlaybackStatus"] == "Paused" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("state not updated")
		}
	}
	call(playerIface, "Stop", "") // no stop or pause offered
	call(playerIface, "PlayPause", "")
	wantAction(t, acts, "play")
	pl.SetMediaSession(osmedia.Session{State: "none"})
	waitCall(t, bus, "ReleaseName")
}

func TestClean(t *testing.T) {
	long := strings.Repeat("é", 1000)
	s := clean(osmedia.Session{Title: long, Artist: "a\xffb", State: "weird", HasPosition: true,
		Position: math.Inf(1), Duration: 10, Rate: math.NaN()})
	if len(s.Title) > maxText || !strings.HasPrefix(long, s.Title) || s.Artist != "a\uFFFDb" || s.State != "none" ||
		s.HasPosition || s.Rate != 1 {
		t.Errorf("clean %+v", s)
	}
}

func TestNoConnectWithoutSession(t *testing.T) {
	dialed := make(chan struct{}, 1)
	pl := newPlayer(func(ctx context.Context) (*dbus.Conn, error) {
		dialed <- struct{}{}
		return nil, context.Canceled
	})
	defer pl.Close()
	pl.SetMediaActionHandler(func(string, float64) {})
	pl.SetMediaSession(osmedia.Session{State: "none"})
	select {
	case <-dialed:
		t.Fatal("dialed without a session")
	case <-time.After(100 * time.Millisecond):
	}
}

// The artwork is the browser's PNG in a file of the player's own, only
// the user's; a new one replaces it, and closing removes it.
func TestArtwork(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	pl, _, peer, _ := startPlayer(t)
	meta := func() map[string]any {
		out := map[string]any{}
		if entries, ok := getAll(t, peer, playerIface)["Metadata"].([]dbus.DictEntry); ok {
			for _, e := range entries {
				out[e.Key.(string)] = e.Value.(dbus.Variant).Value
			}
		}
		return out
	}
	if _, ok := meta()["mpris:artUrl"]; ok {
		t.Fatal("artwork without one")
	}
	art := func(b []byte) string {
		t.Helper()
		pl.SetMediaSession(osmedia.Session{Title: "Song", State: "playing", Actions: []string{"pause"}, Artwork: b})
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if u, _ := meta()["mpris:artUrl"].(string); u != "" {
				pu, err := url.Parse(u)
				if err != nil || pu.Scheme != "file" {
					t.Fatalf("artUrl %q", u)
				}
				if got, err := os.ReadFile(pu.Path); err == nil && string(got) == string(b) {
					fi, _ := os.Stat(pu.Path)
					if fi.Mode().Perm() != 0o600 {
						t.Errorf("mode %v", fi.Mode())
					}
					return pu.Path
				}
			}
		}
		t.Fatal("no artwork file")
		return ""
	}
	first := art([]byte("\x89PNG one"))
	second := art([]byte("\x89PNG two"))
	if first == second {
		t.Fatal("the same file for new artwork")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("the old artwork file stayed: %v", err)
	}
	pl.Close()
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Errorf("the artwork file stayed after Close: %v", err)
	}
}
