package host

import (
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// The OS media controls for a tab process: the tab reports its media
// session (KMediaSession), the browser shows it with the site of the
// document it committed (Options.OnMediaSession) and sends the
// controls' actions back (MediaAction). A tab reports at most every
// mediaReportGap; the latest report is delivered after it.

const mediaReportGap = 100 * time.Millisecond

// MediaSession is a tab's media session with the site the browser
// names for it (the committed top-level document's origin, "null" for
// a local one).
type MediaSession struct {
	proto.MediaSession
	Origin string
}

type mediaState struct {
	mu      sync.Mutex
	last    time.Time
	pending *proto.MediaSession
	timer   *time.Timer
}

func (t *Tab) mediaSessionMsg(m wire.Msg) error {
	if m.ID != 0 {
		return errors.New("host: media session as a call")
	}
	s, err := proto.DecodeMediaSession(m.Payload)
	if err != nil {
		return err
	}
	t.media.mu.Lock()
	defer t.media.mu.Unlock()
	t.media.pending = &s
	if wait := mediaReportGap - time.Since(t.media.last); wait > 0 {
		if t.media.timer == nil {
			t.media.timer = time.AfterFunc(wait, t.deliverMediaSession)
		}
		return nil
	}
	go t.deliverMediaSession()
	return nil
}

// deliverMediaSession passes the latest report to the browser.
func (t *Tab) deliverMediaSession() {
	t.media.mu.Lock()
	s := t.media.pending
	t.media.pending, t.media.timer = nil, nil
	if s != nil {
		t.media.last = time.Now()
	}
	t.media.mu.Unlock()
	if s == nil || t.o.OnMediaSession == nil {
		return
	}
	origin := "null"
	if top, ok := t.net.Docs.Top(); ok {
		origin = noticeOrigin(top) // pointerlock.go: the committed URL's site
	}
	t.stateMu.Lock()
	closed := t.closed
	t.stateMu.Unlock()
	if !closed {
		t.o.OnMediaSession(MediaSession{MediaSession: *s, Origin: origin})
	}
}

// MediaAction sends an action of the OS media controls to the tab's
// page (seekTime: the seekto time in seconds, NaN otherwise).
func (t *Tab) MediaAction(action string, seekTime float64) error {
	i := slices.Index(proto.MediaActions, action)
	if i < 0 || (action == "seekto" && (math.IsNaN(seekTime) || math.IsInf(seekTime, 0) || seekTime < 0)) {
		return errors.New("host: bad media action")
	}
	if action != "seekto" {
		seekTime = math.NaN()
	}
	t.autoplayMediaAction(action) // autoplay.go
	return t.mux.Notify(proto.KMediaAction, proto.MediaAction{Action: uint8(i), Seek: seekTime}.Encode())
}
