package ui

import (
	"bytes"
	"image"
	"io"
	"math"
	"net/url"
	"slices"

	"browser/engine"
	"browser/internal/i18n"
	"browser/platform"
	"browser/platform/osmedia"
)

// The OS media controls (Android's notification shade and lock screen,
// later the desktop ones): the session of the tab that started playing
// last is shown (osmedia.Controls), and its actions go to that
// tab's page (engine.Page.MediaAction, or the tab process's).

type tabMediaSession struct {
	t   *tab
	gen uint64 // the page it came from (tab.x.pageGen)
	s   engine.MediaSession
	seq uint64 // when it last started playing
}

type mediaControls struct {
	sessions []tabMediaSession
	seq      uint64
	shown    *tab // whose session the controls show
	last     *osmedia.Session
	handler  bool             // the window's action handler is set
	ctl      osmedia.Controls // platform.MediaControls(b.win), once looked up
	looked   bool
	// artImg is the artwork image last encoded, artPNG its PNG.
	artImg image.Image
	artPNG []byte
}

// mediaHooks adds the media session callback of t's page.
func mediaHooks(cfg *engine.Config, t *tab) {
	gen := t.x.pageGen.Load()
	cfg.OnMediaSession = func(s engine.MediaSession) {
		t.post(func(b *Browser) { b.mediaSessionChanged(t, gen, s) })
	}
}

func (b *Browser) mediaSessionChanged(t *tab, gen uint64, s engine.MediaSession) {
	mc := &b.mediaCtl
	i := -1
	for j, e := range mc.sessions {
		if e.t == t {
			i = j
		}
	}
	switch {
	case s.State == "none" || gen != t.x.pageGen.Load():
		if i >= 0 && (s.State == "none" && mc.sessions[i].gen == gen) {
			mc.sessions = slices.Delete(mc.sessions, i, i+1) // clears the vacated slot
		}
	case i >= 0:
		e := &mc.sessions[i]
		if s.State == "playing" && (e.s.State != "playing" || e.gen != gen) {
			mc.seq++
			e.seq = mc.seq
		}
		e.s, e.gen = s, gen
	default:
		mc.seq++
		mc.sessions = append(mc.sessions, tabMediaSession{t: t, gen: gen, s: s, seq: mc.seq})
	}
	b.publishMedia()
}

// publishMedia shows the session of the tab that started playing last
// (a playing one first), or removes the controls.
func (b *Browser) publishMedia() {
	mc := &b.mediaCtl
	if !mc.looked {
		mc.looked = true
		mc.ctl = platform.MediaControls(b.win)
	}
	ctl := mc.ctl
	if ctl == nil {
		return
	}
	if !mc.handler {
		mc.handler = true
		ctl.SetMediaActionHandler(func(action string, seekTime float64) {
			b.postUser(func() { b.mediaAction(action, seekTime) })
		})
	}
	// Sessions of closed tabs and replaced pages go.
	live := mc.sessions[:0]
	for _, e := range mc.sessions {
		if b.hasTab(e.t) && e.gen == e.t.x.pageGen.Load() && e.t.x.disc == nil {
			live = append(live, e)
		}
	}
	clear(mc.sessions[len(live):])
	mc.sessions = live
	var best *tabMediaSession
	for i := range mc.sessions {
		e := &mc.sessions[i]
		switch {
		case best == nil:
			best = e
		case (e.s.State == "playing") != (best.s.State == "playing"):
			if e.s.State == "playing" {
				best = e
			}
		case e.seq > best.seq:
			best = e
		}
	}
	cur := osmedia.Session{State: "none"}
	mc.shown = nil
	if best != nil {
		mc.shown = best.t
		cur = b.mediaShown(best.t, best.s)
	}
	if mc.last != nil && sameShownMedia(*mc.last, cur) {
		return
	}
	mc.last = &cur
	ctl.SetMediaSession(cur)
}

// mediaShown is what the controls show for t's session: the page's
// metadata, else the tab's title and the site; a private tab's only as
// "Private tab".
func (b *Browser) mediaShown(t *tab, s engine.MediaSession) osmedia.Session {
	m := osmedia.Session{Title: s.Title, Artist: s.Artist, Album: s.Album, State: s.State, Actions: s.Actions,
		Duration: s.Duration, Position: s.Position, Rate: s.Rate, HasPosition: s.HasPosition}
	if t.priv {
		m.Title, m.Artist, m.Album = i18n.T("mediacontrols.private_title", "Private tab"), "", ""
		return m
	}
	m.Artwork = b.mediaArtworkPNG(s.ArtworkImage)
	if m.Title == "" {
		m.Title = t.title
	}
	// The site always shows, named by the browser: a page's own
	// artist line cannot pass for another site's.
	if u, err := url.Parse(s.Origin); err == nil && u.Hostname() != "" {
		switch host := u.Hostname(); m.Artist {
		case "", host:
			m.Artist = host
		default:
			m.Artist += " · " + host
		}
	}
	return m
}

// mediaArtworkPNG is the PNG the OS controls get for img (nil: none):
// encoded here from the decoded image, once per image.
func (b *Browser) mediaArtworkPNG(img image.Image) []byte {
	mc := &b.mediaCtl
	if img == nil {
		return nil
	}
	if img != mc.artImg {
		mc.artImg, mc.artPNG = img, osmedia.ArtworkPNG(img)
	}
	return mc.artPNG
}

func sameShownMedia(a, b osmedia.Session) bool {
	return bytes.Equal(a.Artwork, b.Artwork) && slices.Equal(a.Actions, b.Actions) && a.Title == b.Title && a.Artist == b.Artist && a.Album == b.Album &&
		a.State == b.State && a.Duration == b.Duration && a.Position == b.Position && a.Rate == b.Rate && a.HasPosition == b.HasPosition
}

// mediaAction runs an action of the OS controls in the tab they show.
func (b *Browser) mediaAction(action string, seekTime float64) {
	t := b.mediaCtl.shown
	if t == nil || !b.hasTab(t) {
		return
	}
	if action == "focus" {
		for i, x := range b.tabs {
			if x == t {
				b.switchTab(i)
			}
		}
		return
	}
	if action == "seekto" && (math.IsNaN(seekTime) || math.IsInf(seekTime, 0) || seekTime < 0) {
		return
	}
	if p, ok := t.page.(interface{ MediaAction(string, float64) }); ok {
		p.MediaAction(action, seekTime)
	}
}

// mediaTabGone updates the controls after t closed.
func (b *Browser) mediaTabGone(t *tab) {
	for _, e := range b.mediaCtl.sessions {
		if e.t == t {
			b.publishMedia()
			return
		}
	}
}

// closeMediaControls releases the window's media controls (the MPRIS
// player's bus name) when the window closes.
func (b *Browser) closeMediaControls() {
	ctl := b.mediaCtl.ctl
	if w, ok := ctl.(platform.Window); ok && w == b.win {
		return // the window's own (Android): win.Close
	}
	if c, ok := ctl.(io.Closer); ok {
		c.Close()
	}
}
