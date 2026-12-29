package webapi

import (
	"net/url"
	"strings"

	"browser/dom"
)

// YouTube's player uses document visibility and script-initiated pauses
// to stop background playback. Keep those signals separate from the real
// visibility used by rendering, timer throttling, media suspension and the
// back/forward cache. This compatibility policy belongs to each frame's
// own URL, including embedded youtube-nocookie.com players.
func youtubeBackgroundURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, site := range []string{"youtube.com", "youtube-nocookie.com"} {
		if host == site || strings.HasSuffix(host, "."+site) {
			return true
		}
	}
	return false
}

func (w *Window) scriptHidden() bool { return w.hidden && !w.youtubeBackground }

func (w *Window) suppressYouTubeBackgroundEvent(target dom.EventTarget, typ string) bool {
	if !w.youtubeBackground || w.doc == nil {
		return false
	}
	if target != w && target != w.doc && target != &w.doc.Node {
		return false
	}
	switch typ {
	case "visibilitychange", "webkitvisibilitychange":
		return true
	case "blur":
		return w.hidden
	}
	// Navigation's pagehide/freeze/unload events still run their cleanup.
	return false
}

func mediaUserInputEvent(typ string) bool {
	switch typ {
	case "click", "auxclick", "keydown", "keyup", "keypress", "pointerdown", "pointerup", "touchstart", "touchend":
		return true
	}
	return false
}

// Only the script binding uses this guard. Native controls, audio-focus
// loss, source changes, errors, ending, freezing and closing still stop
// the player normally. A user's Media Session action or trusted input
// handler may also pause through the script binding while hidden.
func (m *mediaEl) keepYouTubePlaying() bool {
	w := m.w
	return w.youtubeBackground && w.hidden && w.mediaActionDepth == 0 &&
		!m.paused && m.player != nil && !m.endedPlayback() && !w.frozenNow()
}
