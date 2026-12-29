//go:build linux || ios

package android

import (
	"math"
	"slices"

	"browser/platform/osmedia"
)

// The OS media controls (MediaControls.java): MEDIA_SESSION sends the
// session the browser shows, MEDIA_ACTION brings the controls' actions.

// mediaActions are the MEDIA_SESSION action bits and MEDIA_ACTION codes,
// by index; mediaFocus opens the browser on the playing tab.
var mediaActions = []string{"play", "pause", "previoustrack", "nexttrack", "seekbackward", "seekforward", "seekto", "skipad", "stop"}

const (
	mediaFocus     = 100
	maxMediaMillis = math.MaxUint32 - 1
	maxMediaText   = 1024 // bytes the shell gets of a title, artist or album
)

var _ osmedia.Controls = (*Window)(nil)

// SetMediaSession implements osmedia.Controls.
func (w *Window) SetMediaSession(s osmedia.Session) { w.c.send(gMediaSession, mediaSessionPayload(s)) }

// mediaSessionPayload is s as a MEDIA_SESSION.
func mediaSessionPayload(s osmedia.Session) []byte {
	state := uint32(0)
	switch s.State {
	case "paused":
		state = 1
	case "playing":
		state = 2
	}
	var bits uint32
	for i, a := range mediaActions {
		if slices.Contains(s.Actions, a) {
			bits |= 1 << i
		}
	}
	ms := func(sec float64) uint32 {
		if math.IsNaN(sec) || sec <= 0 {
			return 0
		}
		return uint32(math.Min(sec*1000, maxMediaMillis))
	}
	rate := s.Rate
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		rate = 0
	}
	rate = math.Max(-16, math.Min(16, rate))
	return (new(enc).u32(state).u32(bits).bool(s.HasPosition).u32(ms(s.Duration)).u32(ms(s.Position)).
		i32(int(rate * 1000)).str(clipUTF8(s.Title, maxMediaText)).str(clipUTF8(s.Artist, maxMediaText)).str(clipUTF8(s.Album, maxMediaText))).b
}

// SetMediaActionHandler implements osmedia.Controls.
func (w *Window) SetMediaActionHandler(fn func(action string, seekTime float64)) {
	w.notifMu.Lock()
	w.mediaHandler = fn
	w.notifMu.Unlock()
}

// mediaAction handles a MEDIA_ACTION.
func (w *Window) mediaAction(p []byte) {
	d := newDec(p)
	code, seek := d.u32(), d.u32()
	if !d.ok {
		return
	}
	action := ""
	switch {
	case code == mediaFocus:
		action = "focus"
	case int(code) < len(mediaActions):
		action = mediaActions[code]
	default:
		return
	}
	at := math.NaN()
	if action == "seekto" {
		if seek == math.MaxUint32 {
			return
		}
		at = float64(seek) / 1000
	}
	w.notifMu.Lock()
	fn := w.mediaHandler
	w.notifMu.Unlock()
	if fn != nil {
		fn(action, at)
	}
}
