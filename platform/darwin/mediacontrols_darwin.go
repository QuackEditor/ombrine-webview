//go:build darwin && !ios

package darwin

// OS media controls on macOS: Now Playing (Control Center, the menu bar's
// Now Playing item, the lock screen, media keys and AirPods) through the
// MediaPlayer framework's MPNowPlayingInfoCenter and
// MPRemoteCommandCenter. They belong to the process, not a window: the
// window that last showed a session owns them until it shows none or
// closes. All MediaPlayer calls run on the main thread; the command
// handlers are blocks that call the owner window's handler (portable
// parts in mediacontrols.go).

import (
	"bytes"
	"image/png"
	"math"
	"sync"
	"unicode/utf8"

	"github.com/ebitengine/purego"

	"browser/platform/osmedia"
)

const fwMediaPlayer = "/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer"

var _ osmedia.Controls = (*Window)(nil)

type nowPlayingState struct {
	mu       sync.Mutex
	owner    *Window
	sess     osmedia.Session
	handlers map[*Window]func(action string, seekTime float64)
	queued   bool   // a publish is scheduled on the main thread
	err      string // the first failure (tests)

	// Main thread only.
	loaded, ok bool
	targets    bool               // the command handlers are installed
	keys       map[string]uintptr // MediaPlayer's NSString key constants
	art        npArtwork
}

// npArtwork is the session's artwork as an MPMediaItemArtwork (main
// thread only).
type npArtwork struct {
	png     []byte  // the browser's PNG it was made from
	artwork uintptr // retained; 0 for none
}

var nowPlaying nowPlayingState

// SetMediaActionHandler implements osmedia.Controls.
func (w *Window) SetMediaActionHandler(fn func(action string, seekTime float64)) {
	np := &nowPlaying
	np.mu.Lock()
	defer np.mu.Unlock()
	if w.isClosed() { // under np.mu: closeMedia has run or waits for it
		return
	}
	if np.handlers == nil {
		np.handlers = map[*Window]func(string, float64){}
	}
	np.handlers[w] = fn
}

// SetMediaSession implements osmedia.Controls.
func (w *Window) SetMediaSession(s osmedia.Session) {
	np := &nowPlaying
	if s.State != "playing" && s.State != "paused" {
		s.State = "none"
	}
	np.mu.Lock()
	defer np.mu.Unlock()
	if w.isClosed() { // under np.mu: closeMedia has run or waits for it
		return
	}
	switch {
	case s.State != "none":
		np.owner, np.sess = w, s
	case np.owner == w:
		np.owner, np.sess = nil, osmedia.Session{State: "none"}
	default:
		return // another window's session stays
	}
	np.schedule()
}

// closeMedia drops w's session and handler (Window.Close).
func (w *Window) closeMedia() {
	np := &nowPlaying
	np.mu.Lock()
	defer np.mu.Unlock()
	delete(np.handlers, w)
	if np.owner == w {
		np.owner, np.sess = nil, osmedia.Session{State: "none"}
		np.schedule()
	}
}

// schedule publishes the latest state on the main thread (np.mu held;
// one publish in flight at a time).
func (np *nowPlayingState) schedule() {
	if np.queued {
		return
	}
	np.queued = true
	mainAsync(np.publish)
}

func (np *nowPlayingState) fail(what string) {
	np.mu.Lock()
	if np.err == "" {
		np.err = what
	}
	np.mu.Unlock()
}

// load opens MediaPlayer and reads its key constants (main thread).
func (np *nowPlayingState) load() bool {
	if np.loaded {
		return np.ok
	}
	np.loaded = true
	h, err := purego.Dlopen(fwMediaPlayer, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		np.fail("dlopen MediaPlayer: " + err.Error())
		return false
	}
	np.keys = map[string]uintptr{}
	for _, k := range []string{"MPMediaItemPropertyTitle", "MPMediaItemPropertyArtist", "MPMediaItemPropertyAlbumTitle",
		"MPMediaItemPropertyPlaybackDuration", "MPNowPlayingInfoPropertyElapsedPlaybackTime", "MPNowPlayingInfoPropertyPlaybackRate",
		"MPMediaItemPropertyArtwork"} {
		p, err := purego.Dlsym(h, k)
		if err != nil || p == 0 || deref(p) == 0 {
			np.fail("MediaPlayer: missing " + k)
			return false
		}
		np.keys[k] = deref(p) // the NSString (a constant: never released)
	}
	if class("MPNowPlayingInfoCenter") == 0 || class("MPRemoteCommandCenter") == 0 {
		np.fail("MediaPlayer: classes missing")
		return false
	}
	np.ok = true
	return true
}

// publish shows the latest state (main thread).
func (np *nowPlayingState) publish() {
	np.mu.Lock()
	np.queued = false
	s := np.sess
	np.mu.Unlock()
	if !np.load() {
		return
	}
	withPool(func() {
		np.installTargets()
		cc := msg(class("MPRemoteCommandCenter"), "sharedCommandCenter")
		for _, c := range npCommands {
			if cmd := msg(cc, c); cmd != 0 {
				msg(cmd, "setEnabled:", npEnabled(c, s))
			}
		}
		center := msg(class("MPNowPlayingInfoCenter"), "defaultCenter")
		if center == 0 {
			np.fail("MPNowPlayingInfoCenter defaultCenter")
			return
		}
		if s.State == "none" {
			msg(center, "setNowPlayingInfo:", uintptr(0))
			msg(center, "setPlaybackState:", npState(s))
			np.setArtwork(nil)
			return
		}
		info := msg(class("NSMutableDictionary"), "dictionary")
		set := func(key string, v uintptr) {
			if v != 0 {
				msg(info, "setObject:forKey:", v, np.keys[key])
			}
		}
		num := func(f float64) uintptr { return msg(class("NSNumber"), "numberWithDouble:", f) }
		set("MPMediaItemPropertyTitle", nsString(npText(s.Title)))
		if s.Artist != "" {
			set("MPMediaItemPropertyArtist", nsString(npText(s.Artist)))
		}
		if s.Album != "" {
			set("MPMediaItemPropertyAlbumTitle", nsString(npText(s.Album)))
		}
		set("MPMediaItemPropertyArtwork", np.setArtwork(s.Artwork))
		if s.HasPosition && finiteNP(s.Duration) && finiteNP(s.Position) && finiteNP(s.Rate) {
			set("MPMediaItemPropertyPlaybackDuration", num(s.Duration))
			set("MPNowPlayingInfoPropertyElapsedPlaybackTime", num(s.Position))
			rate := s.Rate
			if s.State != "playing" {
				rate = 0
			}
			set("MPNowPlayingInfoPropertyPlaybackRate", num(rate))
		}
		msg(center, "setNowPlayingInfo:", info)
		msg(center, "setPlaybackState:", npState(s))
	})
}

// setArtwork makes the MPMediaItemArtwork for the browser's PNG (nil:
// none) unless it has it already, and returns it (0 for none; main
// thread, in an autorelease pool).
func (np *nowPlayingState) setArtwork(p []byte) uintptr {
	a := &np.art
	if a.artwork != 0 && bytes.Equal(p, a.png) || a.artwork == 0 && len(p) == 0 {
		return a.artwork
	}
	if a.artwork != 0 {
		msg(a.artwork, "release")
	}
	a.png, a.artwork = p, 0
	cfg, err := png.DecodeConfig(bytes.NewReader(p))
	if len(p) == 0 || len(p) > 1<<20 || err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 512 || cfg.Height > 512 {
		return 0
	}
	img := msg(msg(class("NSImage"), "alloc"), "initWithData:", nsData(p)) // +1, kept by the block
	if img == 0 {
		np.fail("NSImage initWithData")
		return 0
	}
	// The handler may run on any thread, after the session changed:
	// it returns its own image (+0), released with the block.
	blk, err := newBlockFn("@@?{CGSize=dd}", blockFn{
		fn:      func(_, _, _ uintptr) uintptr { return img },
		dispose: func() { msg(img, "release") },
	})
	if err != nil {
		msg(img, "release")
		np.fail("artwork block: " + err.Error())
		return 0
	}
	size := nsSize{float64(cfg.Width), float64(cfg.Height)}
	a.artwork = msg(msg(class("MPMediaItemArtwork"), "alloc"), "initWithBoundsSize:requestHandler:", size, blk) // copies blk
	blockReleaseFn(blk)
	if a.artwork == 0 {
		np.fail("MPMediaItemArtwork initWithBoundsSize")
	}
	return a.artwork
}

func finiteNP(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 && f <= 1e9 }

// npText bounds the text MediaPlayer gets (the browser already cuts it
// at 512 bytes).
func npText(s string) string {
	if len(s) > 1024 {
		n := 1024
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}

// installTargets adds a handler block to each command (main thread,
// once; the command center keeps them for the process's life).
func (np *nowPlayingState) installTargets() {
	if np.targets {
		return
	}
	np.targets = true
	cc := msg(class("MPRemoteCommandCenter"), "sharedCommandCenter")
	if cc == 0 {
		np.fail("MPRemoteCommandCenter sharedCommandCenter")
		return
	}
	for _, c := range npCommands {
		cmd := msg(cc, c)
		if cmd == 0 {
			continue
		}
		name := c
		blk, err := newBlock("q@?@", func(event, _, _ uintptr) { np.command(name, event) })
		if err != nil {
			np.fail("block: " + err.Error())
			return
		}
		msg(cmd, "addTargetWithHandler:", blk) // the center copies the block
		blockReleaseFn(blk)
	}
}

// command runs a command's action in the owner window (main thread).
func (np *nowPlayingState) command(cmd string, event uintptr) {
	np.mu.Lock()
	s, fn := np.sess, np.handlers[np.owner]
	np.mu.Unlock()
	a := npAction(cmd, s)
	if a == "" || fn == nil {
		return
	}
	seek := math.NaN()
	if a == "seekto" {
		if event == 0 {
			return
		}
		seek = msgF64(event, "positionTime")
		if !finiteNP(seek) || (s.Duration > 0 && seek > s.Duration) {
			return
		}
	}
	fn(a, seek)
}

// isClosed reports whether Close has started (it then runs closeMedia).
func (w *Window) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}
