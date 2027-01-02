package host

import (
	"bytes"
	"errors"
	"image"
	"image/png"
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
// Artwork is the session's artwork (nil: none): the tab's PNG, decoded
// by the browser within proto.MaxArtworkSide, the same image until the
// tab sends another.
type MediaSession struct {
	proto.MediaSession
	Origin  string
	Artwork image.Image
}

type mediaState struct {
	mu      sync.Mutex
	last    time.Time
	pending *proto.MediaSession
	timer   *time.Timer
	art     image.Image // the last KMediaArtwork
	gen     uint64      // top-level commits: a report is the document's it came under
}

// mediaArtworkMsg takes the tab's artwork (KMediaArtwork): a PNG within
// the limits, else none; more than proto.MaxArtworkPNG ends the tab.
func (t *Tab) mediaArtworkMsg(m wire.Msg) error {
	if m.ID != 0 {
		return errors.New("host: media artwork as a call")
	}
	if len(m.Payload) > proto.MaxArtworkPNG {
		return errors.New("host: media artwork too large")
	}
	img := decodeArtwork(m.Payload)
	t.media.mu.Lock()
	t.media.art = img
	t.media.mu.Unlock()
	return nil
}

// decodeArtwork decodes a tab's artwork PNG (nil: empty, not a PNG, or
// a side over proto.MaxArtworkSide): with the standard library's
// decoder, its size known before any pixel is decoded.
func decodeArtwork(b []byte) (img image.Image) {
	if len(b) == 0 {
		return nil
	}
	defer func() {
		if recover() != nil {
			img = nil
		}
	}()
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > proto.MaxArtworkSide || c.Height > proto.MaxArtworkSide {
		return nil
	}
	img, err = png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != c.Width || img.Bounds().Dy() != c.Height {
		return nil
	}
	return img
}

// mediaCommitted forgets the last document's artwork and its report
// not delivered yet, so neither is shown with the new document's site
// (a new top-level document; under stateMu).
func (t *Tab) mediaCommitted() {
	t.media.mu.Lock()
	t.media.art, t.media.pending = nil, nil
	t.media.gen++
	t.media.mu.Unlock()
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
	s, art, gen := t.media.pending, t.media.art, t.media.gen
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
	t.media.mu.Lock()
	stale := t.media.gen != gen // a commit since: the new document reports
	t.media.mu.Unlock()
	t.stateMu.Lock()
	closed := t.closed
	t.stateMu.Unlock()
	if !closed && !stale {
		t.o.OnMediaSession(MediaSession{MediaSession: *s, Origin: origin, Artwork: art})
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
