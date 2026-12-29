package darwin

// Portable parts of the OS media controls (mediacontrols_darwin.go):
// which MPRemoteCommandCenter commands run which media session action.

import (
	"slices"

	"browser/platform/osmedia"
)

// npCommands are the MPRemoteCommandCenter commands used, by getter.
var npCommands = []string{"playCommand", "pauseCommand", "togglePlayPauseCommand", "stopCommand",
	"nextTrackCommand", "previousTrackCommand", "skipForwardCommand", "skipBackwardCommand",
	"changePlaybackPositionCommand"}

// npAction is the action a command runs for s ("" when the page does
// not offer it): toggle picks play or pause, stop pauses when the page
// has no stop, and a position change is a seekto.
func npAction(cmd string, s osmedia.Session) string {
	a := map[string]string{"playCommand": "play", "pauseCommand": "pause", "stopCommand": "stop",
		"nextTrackCommand": "nexttrack", "previousTrackCommand": "previoustrack",
		"skipForwardCommand": "seekforward", "skipBackwardCommand": "seekbackward",
		"changePlaybackPositionCommand": "seekto"}[cmd]
	switch cmd {
	case "togglePlayPauseCommand":
		a = "play"
		if s.State == "playing" {
			a = "pause"
		}
	case "stopCommand":
		if !slices.Contains(s.Actions, "stop") {
			a = "pause"
		}
	}
	if a == "" || !slices.Contains(s.Actions, a) || (a == "seekto" && !s.HasPosition) {
		return ""
	}
	return a
}

// npEnabled reports whether a command is offered for s.
func npEnabled(cmd string, s osmedia.Session) bool {
	if s.State != "playing" && s.State != "paused" {
		return false
	}
	if cmd == "togglePlayPauseCommand" {
		return slices.Contains(s.Actions, "play") || slices.Contains(s.Actions, "pause")
	}
	return npAction(cmd, osmedia.Session{State: "paused", Actions: s.Actions, HasPosition: s.HasPosition}) != ""
}

// npState is the MPNowPlayingPlaybackState for s (playing 1, paused 2,
// stopped 3).
func npState(s osmedia.Session) uint64 {
	switch s.State {
	case "playing":
		return 1
	case "paused":
		return 2
	}
	return 3
}
