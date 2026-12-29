//go:build !quack

package engine

import (
	"image"
	"math"
	"net/url"
	"slices"

	"browser/netload"
	"browser/resource"
	"browser/webapi"
)

// The OS media controls (notification shade, lock screen, media keys
// and headsets): the page reports the media session of one of its
// documents (Config.OnMediaSession) and runs the controls' actions in
// it (Page.MediaAction).

// MediaSession is a page's media session as the OS controls show it.
// State is "none" (no controls), "paused" or "playing"; Actions are
// those the controls may offer ("play", "pause", "previoustrack",
// "nexttrack", "seekbackward", "seekforward", "seekto", "skipad",
// "stop"). Position (seconds, at the time of the report) advances at
// Rate while playing; HasPosition is false when unknown. Origin is the
// serialized origin of the document ("null" when opaque).
// ArtworkImage is the first of Artwork, fetched and decoded by the
// engine and at most maxArtworkSide on a side (nil until it arrived, or
// none); the same image while the artwork does not change.
type MediaSession struct {
	Title, Artist, Album     string
	Artwork                  []string
	ArtworkImage             image.Image
	State                    string
	Actions                  []string
	Duration, Position, Rate float64
	HasPosition              bool
	Origin                   string
}

// MediaSessionChanged implements webapi.MediaSessionHost.
func (h webHost) MediaSessionChanged(info webapi.MediaSessionInfo) {
	if ds := h.ds; ds != nil && !ds.unloaded {
		ds.p.mediaSessionChanged(ds, info)
	}
}

type mediaSessionDoc struct {
	ds   *docState
	info webapi.MediaSessionInfo
	seq  uint64 // when it last started playing
}

// mediaSessions are the page's documents with a media session (on the
// page goroutine).
type mediaSessions struct {
	docs  []mediaSessionDoc
	seq   uint64
	owner *docState // whose session the controls show
	last  *MediaSession
	art   mediaArtwork
}

// mediaArtwork is the artwork fetched for the shown session.
type mediaArtwork struct {
	ds  *docState
	url string
	img image.Image
	seq uint64
}

// Artwork limits: the response, the decoded image and what the OS
// controls get (they show at most a few hundred pixels).
const (
	maxArtworkBytes  = 4 << 20
	maxArtworkPixels = 16_000_000
	maxArtworkSide   = 512
)

// maxMediaSessionDocs bounds the documents tracked (frames).
const maxMediaSessionDocs = 64

func (p *Page) mediaSessionChanged(ds *docState, info webapi.MediaSessionInfo) {
	ms := &p.msess
	i := slices.IndexFunc(ms.docs, func(d mediaSessionDoc) bool { return d.ds == ds })
	switch {
	case info.State == "none":
		if i >= 0 {
			ms.docs = slices.Delete(ms.docs, i, i+1)
		}
	case i >= 0:
		if info.State == "playing" && ms.docs[i].info.State != "playing" {
			ms.seq++
			ms.docs[i].seq = ms.seq
		}
		ms.docs[i].info = info
	default:
		if len(ms.docs) == maxMediaSessionDocs {
			ms.docs = slices.Delete(ms.docs, 0, 1)
		}
		ms.seq++
		ms.docs = append(ms.docs, mediaSessionDoc{ds: ds, info: info, seq: ms.seq})
	}
	p.reportMediaSession()
}

// mediaSessionGone forgets a document that unloads.
func (p *Page) mediaSessionGone(ds *docState) {
	ms := &p.msess
	if i := slices.IndexFunc(ms.docs, func(d mediaSessionDoc) bool { return d.ds == ds }); i >= 0 {
		ms.docs = slices.Delete(ms.docs, i, i+1)
		p.reportMediaSession()
	}
}

// reportMediaSession picks the session the controls show, of the
// current top-level document's tree (a playing one first, then the
// top-level document's, then the one that reported last) and reports
// it when it changed.
func (p *Page) reportMediaSession() {
	ms := &p.msess
	var best *mediaSessionDoc
	for i := range ms.docs {
		d := &ms.docs[i]
		if d.ds.unloaded || d.ds.top() != p.cur {
			continue // not shown (in the back/forward cache, or leaving)
		}
		switch {
		case best == nil:
			best = d
		case (d.info.State == "playing") != (best.info.State == "playing"):
			if d.info.State == "playing" {
				best = d
			}
		case (d.ds.parent == nil) != (best.ds.parent == nil):
			if d.ds.parent == nil {
				best = d
			}
		case d.seq > best.seq:
			best = d
		}
	}
	cur := &MediaSession{State: "none"}
	ms.owner = nil
	if best == nil && ms.art.ds != nil {
		ms.art = mediaArtwork{seq: ms.art.seq + 1} // a late fetch is dropped; the document is not kept
	}
	if best != nil {
		ms.owner = best.ds
		i := best.info
		cur = &MediaSession{Title: i.Title, Artist: i.Artist, Album: i.Album, Artwork: i.Artwork, State: i.State, Actions: i.Actions,
			Duration: i.Duration, Position: i.Position, Rate: i.Rate, HasPosition: i.HasPosition, Origin: best.ds.org.Serialize()}
		art := ""
		if len(i.Artwork) > 0 {
			art = i.Artwork[0]
		}
		cur.ArtworkImage = p.mediaArtwork(best.ds, art)
	}
	if (ms.last == nil && cur.State == "none") || (ms.last != nil && sameMediaSession(ms.last, cur)) {
		return // nothing new (a page never had a session: nothing to remove)
	}
	ms.last = cur
	if f := p.cfg.OnMediaSession; f != nil {
		f(*cur)
	}
}

func sameMediaSession(a, b *MediaSession) bool {
	return a.Title == b.Title && a.Artist == b.Artist && a.Album == b.Album && slices.Equal(a.Artwork, b.Artwork) &&
		a.State == b.State && slices.Equal(a.Actions, b.Actions) && a.Duration == b.Duration && a.Position == b.Position &&
		a.Rate == b.Rate && a.HasPosition == b.HasPosition && a.Origin == b.Origin && a.ArtworkImage == b.ArtworkImage
}

// mediaArtwork returns the artwork image at u for ds's session, if it
// arrived; else it fetches it (an image subresource of ds, under its
// CSP img-src, redirects included: the page chose the URL), and reports
// the session again when it has it.
func (p *Page) mediaArtwork(ds *docState, u string) image.Image {
	a := &p.msess.art
	if a.ds == ds && a.url == u {
		return a.img
	}
	a.seq++
	*a = mediaArtwork{ds: ds, url: u, seq: a.seq}
	pu, err := url.Parse(u)
	if u == "" || err != nil || ds.unloaded {
		return nil
	}
	seq := a.seq
	fonts := p.fonts
	pm := &ds.p.mem
	stop := ds.decodeStop(false)
	var img image.Image
	var sub *future
	sub = ds.fetchSub(pu, netload.DestImage) // the page chose it: its img-src applies (Media Session "fetch image")
	fut := ds.decodeAfter(sub, func(f *future) {
		defer func() {
			if r := recover(); r != nil {
				img = nil
			}
		}()
		img = decodeIconImage(f.resp, resource.Null{DB: fonts}, pm, stop, maxArtworkBytes, maxArtworkPixels, maxArtworkSide, maxArtworkSide)
	})
	ds.onDone(fut, "networking", func() {
		ds.accountBytes(fut.resp)
		if a.seq != seq || a.ds != ds || img == nil {
			return
		}
		a.img = img
		p.reportMediaSession()
	})
	return nil
}

// MediaAction runs an action of the OS media controls in the document
// whose session they show: the page's handler for it, else the
// default on its media element (play, pause, stop, seeks). seekTime is
// the seekto action's time in seconds (NaN otherwise). Safe from any
// goroutine.
func (p *Page) MediaAction(action string, seekTime float64) {
	if !slices.Contains([]string{"play", "pause", "previoustrack", "nexttrack", "seekbackward", "seekforward", "seekto", "skipad", "stop"}, action) {
		return
	}
	if action == "seekto" && (math.IsNaN(seekTime) || math.IsInf(seekTime, 0) || seekTime < 0) {
		return
	}
	p.post("media session", func() {
		ds := p.msess.owner
		if ds == nil || ds.unloaded {
			return
		}
		w, ok := ds.win.(*webWindow)
		if !ok {
			return
		}
		// the user pressed an OS media control to start playback: the
		// page's handler gets user activation, as for input, so its
		// play() passes the autoplay policy. Not for pause or stop: a
		// press meant to silence a page opens no popup for it.
		if mediaActionStartsPlayback(action) && w.HasMediaSessionHandler(action) {
			ds.notifyActivation()
		}
		if !w.MediaSessionActionAt(action, seekTime) {
			w.MediaSessionDefault(action, seekTime)
		}
		p.invalidate() // a paused video's controls, the new position
	})
}

// mediaActionStartsPlayback reports the OS media actions that start
// playback (the ones given user activation).
func mediaActionStartsPlayback(action string) bool {
	switch action {
	case "play", "nexttrack", "previoustrack", "skipad":
		return true
	}
	return false
}
