// Package osmedia holds what the browser and the platform backends with
// OS media controls share (a leaf: platform imports the backends).
package osmedia

// Session is what the OS media controls show (the notification
// shade and lock screen, media keys, headsets): the session of the tab
// that played last. State "none" removes the controls; otherwise
// "paused" or "playing". Actions are those offered ("play", "pause",
// "previoustrack", "nexttrack", "seekbackward", "seekforward",
// "seekto", "skipad", "stop"). Position (seconds, when reported)
// advances at Rate while playing; HasPosition is false when unknown.
// The browser has already reduced a private tab's session to a
// generic title. Artwork is a PNG of at most 512 pixels a side that the
// browser encoded itself (never the site's file; nil: none); the same
// slice while the artwork does not change.
type Session struct {
	Title, Artist, Album     string
	Artwork                  []byte
	State                    string
	Actions                  []string
	Duration, Position, Rate float64
	HasPosition              bool
}

// Controls is implemented by windows whose platform has OS media
// controls. The handler gets the controls' actions (one of
// Session.Actions, or "focus" when the user opens the browser from
// them) with the seekto time in seconds (NaN otherwise); it may be
// called from any goroutine and must not block.
type Controls interface {
	SetMediaSession(Session)
	SetMediaActionHandler(func(action string, seekTime float64))
}
