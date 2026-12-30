package darwin

import (
	"testing"

	"browser/platform/osmedia"
)

func TestNowPlayingMapping(t *testing.T) {
	s := osmedia.Session{State: "playing", Actions: []string{"play", "pause", "nexttrack", "seekto"}, HasPosition: true, Duration: 60}
	for cmd, want := range map[string]string{
		"playCommand": "play", "pauseCommand": "pause", "togglePlayPauseCommand": "pause", "stopCommand": "pause",
		"nextTrackCommand": "nexttrack", "previousTrackCommand": "", "skipForwardCommand": "",
		"changePlaybackPositionCommand": "seekto", "bogus": "",
	} {
		if got := npAction(cmd, s); got != want {
			t.Errorf("%s: %q, want %q", cmd, got, want)
		}
	}
	if npAction("togglePlayPauseCommand", osmedia.Session{State: "paused", Actions: []string{"play"}}) != "play" {
		t.Error("toggle while paused")
	}
	if npAction("changePlaybackPositionCommand", osmedia.Session{State: "playing", Actions: []string{"seekto"}}) != "" {
		t.Error("seek without a position")
	}
	if !npEnabled("nextTrackCommand", s) || npEnabled("previousTrackCommand", s) || !npEnabled("togglePlayPauseCommand", s) ||
		npEnabled("playCommand", osmedia.Session{State: "none", Actions: []string{"play"}}) {
		t.Error("enabled")
	}
	if npState(s) != 1 || npState(osmedia.Session{State: "paused"}) != 2 || npState(osmedia.Session{State: "none"}) != 3 {
		t.Error("state")
	}
}
