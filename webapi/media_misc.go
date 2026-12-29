//go:build !quack

package webapi

// navigator.mediaCapabilities, navigator.mediaSession (MediaSession,
// MediaMetadata) and navigator.requestMediaKeySystemAccess (no key
// systems: always NotSupportedError, as a browser without EME CDMs).

import (
	"fmt"
	"math"
	"mime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"browser/js"
	"browser/media/mstream"
	"browser/media/support"
)

// MediaSessionHost is an optional Host extension notified when the page's
// Media Session changes (the OS media controls).
type MediaSessionHost interface {
	MediaSessionChanged(MediaSessionInfo)
}

// MediaSessionInfo is a window's media session as the OS controls show
// it. State is "none" (no controls: no metadata and no media that
// played audibly), "paused" or "playing". Actions are those the
// controls may offer: the page's handlers and the defaults the browser
// applies to the active media element (MediaSessionDefault).
type MediaSessionInfo struct {
	Title, Artist, Album string
	Artwork              []string // absolute URLs (at most maxSessionArtwork)
	State                string
	Actions              []string
	// Position in seconds at the time of the report, advancing at Rate
	// while playing; HasPosition false when unknown (a live stream).
	Duration, Position, Rate float64
	HasPosition              bool
}

const (
	maxSessionArtwork = 4
	maxSessionText    = 512 // bytes of a title, artist or album
)

type mediaSessionState struct {
	metadata js.Value
	state    string
	handlers map[string]js.Value
	obj      *js.Object
	// setPositionState (pos at posAt, advancing at rate while
	// playing); hasPos false when cleared or never set.
	hasPos         bool
	dur, pos, rate float64
	posAt          time.Time
	// posPlaying: the state was "playing" when the position was last
	// computed (MediaSession), so the time since posAt counts
	posPlaying bool
}

type mediaMetadata struct {
	title, artist, album string
	artwork              []map[string]string
	artObj               js.Value
}

func (w *Window) installMediaMisc() {
	nav := w.classes["Navigator"]
	if nav == nil {
		return
	}
	w.installMediaCapabilities(nav)

	nav.PromiseMethod("requestMediaKeySystemAccess", 2, func(c *Call) js.Value {
		c.Need(2)
		ks := c.Str(0)
		if ks == "" {
			return w.RejectedPromise(TypeErr("Failed to execute 'requestMediaKeySystemAccess' on 'Navigator': The keySystem parameter is empty."))
		}
		return w.RejectedPromise(DOMErr("NotSupportedError", "Unsupported keySystem or supportedConfigurations."))
	})

	// Media Session
	mm := w.DefineClass("MediaMetadata", "", func(c *Call) js.Value {
		md := &mediaMetadata{}
		if o := c.Arg(0).Object(); o != nil {
			str := func(k string) string {
				v, err := o.Get(w.rt, k)
				c.Check(err)
				if v.IsUndefined() {
					return ""
				}
				return w.toStr(v)
			}
			md.title, md.artist, md.album = str("title"), str("artist"), str("album")
			if v, err := o.Get(w.rt, "artwork"); err == nil && v.Object() != nil {
				md.artwork = w.parseArtwork(c, v)
			}
		}
		c.This.Object().SetHost(md)
		return js.Undefined
	}, 0)
	mdh := func(c *Call) *mediaMetadata { return HostAs[*mediaMetadata](c) }
	strProp := func(name string, f func(*mediaMetadata) *string) {
		mm.Prop(name, func(c *Call) js.Value { return Str(*f(mdh(c))) }, func(c *Call, v js.Value) {
			*f(mdh(c)) = w.toStr(v)
			w.mediaSessionUpdate()
		})
	}
	strProp("title", func(m *mediaMetadata) *string { return &m.title })
	strProp("artist", func(m *mediaMetadata) *string { return &m.artist })
	strProp("album", func(m *mediaMetadata) *string { return &m.album })
	mm.Prop("artwork", func(c *Call) js.Value {
		md := mdh(c)
		if md.artObj.IsUndefined() || md.artObj.Object() == nil {
			var vals []js.Value
			for _, a := range md.artwork {
				o := w.rt.NewObject()
				for _, k := range []string{"src", "sizes", "type"} {
					_ = o.Set(w.rt, k, Str(a[k]))
				}
				vals = append(vals, o.Value())
			}
			arr := w.rt.NewArray(vals...)
			md.artObj = arr.Value()
		}
		return md.artObj
	}, func(c *Call, v js.Value) {
		md := mdh(c)
		md.artwork = w.parseArtwork(c, v)
		md.artObj = js.Undefined
		w.mediaSessionUpdate()
	})

	ms := w.DefineClass("MediaSession", "", nil, 0)
	st := &mediaSessionState{metadata: js.Null, state: "none", handlers: map[string]js.Value{}}
	w.mediaSession = st
	ms.Prop("metadata", func(c *Call) js.Value { return st.metadata }, func(c *Call, v js.Value) {
		if v.IsNullish() {
			st.metadata = js.Null
		} else if o := v.Object(); o != nil {
			if _, ok := o.Host().(*mediaMetadata); !ok {
				c.TypeError("Failed to set the 'metadata' property on 'MediaSession': The provided value is not of type 'MediaMetadata'.")
			}
			st.metadata = v
		} else {
			c.TypeError("Failed to set the 'metadata' property on 'MediaSession': The provided value is not of type 'MediaMetadata'.")
		}
		w.mediaSessionUpdate()
	})
	ms.Prop("playbackState", func(c *Call) js.Value { return Str(st.state) }, func(c *Call, v js.Value) {
		s := w.toStr(v)
		if s == "none" || s == "paused" || s == "playing" {
			st.state = s
			w.mediaSessionUpdate()
		}
	})
	actions := []string{"play", "pause", "seekbackward", "seekforward", "previoustrack", "nexttrack", "skipad", "stop", "seekto",
		"togglemicrophone", "togglecamera", "hangup", "previousslide", "nextslide", "enterpictureinpicture", "voiceactivity"}
	ms.Method("setActionHandler", 2, func(c *Call) js.Value {
		c.Need(2)
		a := c.Str(0)
		ok := false
		for _, x := range actions {
			if x == a {
				ok = true
			}
		}
		if !ok {
			c.TypeError("Failed to execute 'setActionHandler' on 'MediaSession': The provided value '%s' is not a valid enum value of type MediaSessionAction.", a)
		}
		h := c.Arg(1)
		if h.IsNullish() {
			delete(st.handlers, a)
		} else if !h.IsCallable() {
			c.TypeError("Failed to execute 'setActionHandler' on 'MediaSession': The callback provided as parameter 2 is not a function.")
		} else {
			st.handlers[a] = h
		}
		w.mediaSessionUpdate()
		return js.Undefined
	})
	ms.Method("setPositionState", 0, func(c *Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			num := func(k string, def float64) float64 {
				v, err := o.Get(w.rt, k)
				c.Check(err)
				if v.IsUndefined() {
					return def
				}
				return w.toNum(v)
			}
			d, p, r := num("duration", math.NaN()), num("position", 0), num("playbackRate", 1)
			if math.IsNaN(p) || math.IsInf(p, 0) || math.IsNaN(r) || math.IsInf(r, 0) {
				c.TypeError("Failed to execute 'setPositionState' on 'MediaSession': The provided double value is non-finite.")
			}
			if math.IsNaN(d) || d < 0 { // +Inf: a live stream
				c.TypeError("Failed to execute 'setPositionState' on 'MediaSession': The provided duration cannot be less than zero.")
			}
			if p < 0 || p > d {
				c.TypeError("Failed to execute 'setPositionState' on 'MediaSession': The provided position cannot be greater than the duration.")
			}
			if r == 0 {
				c.TypeError("Failed to execute 'setPositionState' on 'MediaSession': The provided playbackRate cannot be equal to zero.")
			}
			st.hasPos, st.dur, st.pos, st.rate, st.posAt = true, d, p, r, time.Now()
		} else {
			st.hasPos = false // no argument clears it
		}
		w.mediaSessionUpdate()
		return js.Undefined
	})
	ms.PromiseMethod("setMicrophoneActive", 1, func(c *Call) js.Value { return w.ResolvedPromise(js.Undefined) })
	ms.PromiseMethod("setCameraActive", 1, func(c *Call) js.Value { return w.ResolvedPromise(js.Undefined) })
	msObj := w.rt.NewHostObject(ms.JS, st)
	st.obj = msObj
	nav.Getter("mediaSession", func(c *Call) js.Value { return msObj.Value() })
}

// installMediaCapabilities defines MediaCapabilities and
// navigator.mediaCapabilities on nav: Navigator in windows,
// WorkerNavigator in workers (worker_scope.go), as Chromium exposes it
// in every worker kind ([Exposed=(Window,Worker)]).
func (w *Window) installMediaCapabilities(nav *Class) {
	if nav == nil {
		return
	}
	mc := w.DefineClass("MediaCapabilities", "", nil, 0)
	info := func(c *Call, decoding bool) js.Value {
		cfg := c.Arg(0).Object()
		name := "decodingInfo"
		if !decoding {
			name = "encodingInfo"
		}
		if cfg == nil {
			return w.RejectedPromise(TypeErr("Failed to execute '%s' on 'MediaCapabilities': parameter 1 is not of type 'Media%sConfiguration'.", name, map[bool]string{true: "Decoding", false: "Encoding"}[decoding]))
		}
		get := func(o *js.Object, k string) js.Value {
			if o == nil {
				return js.Undefined
			}
			v, err := o.Get(w.rt, k)
			if err != nil {
				panic(throwSignal{err})
			}
			return v
		}
		dict, enum := "MediaDecodingConfiguration", "MediaDecodingType"
		valid := map[string]bool{"file": true, "media-source": true, "webrtc": true}
		if !decoding {
			dict, enum = "MediaEncodingConfiguration", "MediaEncodingType"
			// Chromium (156) no longer accepts "record" (a TypeError, like
			// any unknown type): pages ask MediaRecorder.isTypeSupported
			valid = map[string]bool{"webrtc": true}
		}
		tv := get(cfg, "type")
		if tv.IsUndefined() {
			return w.RejectedPromise(TypeErr("Failed to execute '%s' on 'MediaCapabilities': Failed to read the 'type' property from '%s': Required member is undefined.", name, dict))
		}
		typ := w.toStr(tv)
		if !valid[typ] {
			return w.RejectedPromise(TypeErr("Failed to execute '%s' on 'MediaCapabilities': Failed to read the 'type' property from '%s': The provided value '%s' is not a valid enum value of type %s.", name, dict, typ, enum))
		}
		vid := get(cfg, "video").Object()
		aud := get(cfg, "audio").Object()
		if vid == nil && aud == nil {
			return w.RejectedPromise(TypeErr("Failed to execute '%s' on 'MediaCapabilities': The configuration dictionary has neither |video| nor |audio| specified.", name))
		}
		supported, smooth, powerEfficient := true, true, aud != nil && vid == nil
		var noPlat bool
		if decoding {
			noPlat = w.noPlatformVideo()
		} else {
			noPlat = w.noPlatformVideoEncoding()
		}
		check := func(o *js.Object, video bool) {
			if o == nil {
				return
			}
			ct := w.toStr(get(o, "contentType"))
			essence, codecs, _, ok := support.ParseType(ct)
			if !ok {
				panic(throwSignal{TypeErr("Failed to execute '%s' on 'MediaCapabilities': The provided type '%s' is not a valid MIME type.", name, ct)})
			}
			if typ != "webrtc" {
				// Chromium (156) answers supported: false (with a console
				// warning, not a TypeError) unless the type names exactly
				// one unambiguous codec: canPlayType "probably" (no
				// "avc1", "mp4a.40", codec-less "video/webm"; audio/mpeg
				// and audio/flac imply theirs) and not the legacy
				// "vp9"/"vp9.0" strings canPlayType accepts.
				if len(codecs) > 1 || support.CanPlayTypeFor(ct, noPlat) != "probably" ||
					video && len(codecs) == 1 && mcLegacyVP9(codecs[0]) {
					supported = false
				}
			}
			switch {
			case typ == "webrtc":
				// the codecs RTCRtpSender/RTCRtpReceiver.getCapabilities
				// list (what a call can negotiate)
				if !w.rtcContentTypeSupported(ct, video, !decoding) {
					supported = false
				}
				return
			case typ == "media-source":
				if !support.IsTypeSupportedFor(ct, noPlat) {
					supported = false
				}
			default:
				if support.CanPlayTypeFor(ct, noPlat) == "" {
					supported = false
				}
			}
			if video && len(codecs) == 1 {
				canon, _ := support.CanonicalCodec(codecs[0])
				width := w.toNum(get(o, "width"))
				height := w.toNum(get(o, "height"))
				fps := w.toNum(get(o, "framerate"))
				// Outside the platform decoder's limits only Go can play it.
				softwareOnly := noPlat
				if decoding && !noPlat && support.PlatformSizeExcluded(canon, width, height) {
					if support.NeedsPlatform(ct) {
						supported = false
					}
					softwareOnly = true
				}
				if !support.SmoothFor(canon, width, height, fps, softwareOnly) {
					smooth = false
				}
				// a hardware/OS decoder (VA-API, Media Foundation,
				// VideoToolbox), not one of our Go decoders
				powerEfficient = support.HardwareDecodesFor(canon, softwareOnly)
			}
			_ = essence
		}
		check(vid, true)
		check(aud, false)
		r := w.rt.NewObject()
		_ = r.Set(w.rt, "supported", Bool(supported))
		_ = r.Set(w.rt, "smooth", Bool(supported && smooth))
		_ = r.Set(w.rt, "powerEfficient", Bool(supported && powerEfficient))
		if decoding {
			_ = r.Set(w.rt, "keySystemAccess", js.Null)
		}
		// no "configuration" member: Chromium (156) dropped it
		return w.ResolvedPromise(r.Value())
	}
	mc.PromiseMethod("decodingInfo", 1, func(c *Call) js.Value { return info(c, true) })
	mc.PromiseMethod("encodingInfo", 1, func(c *Call) js.Value { return info(c, false) })
	mcObj := w.rt.NewHostObject(mc.JS, &struct{}{})
	nav.Getter("mediaCapabilities", func(c *Call) js.Value { return mcObj.Value() })
}

// mcLegacyVP9 reports the legacy VP9 codec strings ("vp9", "vp9.0"):
// ambiguous for MediaCapabilities (no level or bit depth), as in
// Chromium, though canPlayType answers "probably" for them in WebM.
func mcLegacyVP9(e string) bool {
	e = strings.TrimSpace(e)
	return e == "vp9" || e == "vp9.0"
}

// sessionArtwork returns the http(s) artwork URLs, best first for the
// OS controls (declared size nearest 512 px, a small image last; the
// page's order otherwise), at most maxSessionArtwork.
func (w *Window) sessionArtwork(art []map[string]string) []string {
	type cand struct {
		u     string
		score int
	}
	var cs []cand
	for _, a := range art {
		if u, err := w.resolveURL(a["src"]); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			cs = append(cs, cand{u.String(), artworkScore(a["sizes"])})
		}
	}
	slices.SortStableFunc(cs, func(a, b cand) int { return a.score - b.score })
	var out []string
	for _, c := range cs[:min(len(cs), maxSessionArtwork)] {
		out = append(out, c.u)
	}
	return out
}

// artworkScore ranks a MediaImage's sizes for the OS controls (lower is
// better): the largest declared side, nearest 512 px; under 256 px
// after every larger one, a larger one before a smaller one as far
// away; "any" (a vector image) as 512; none as 300.
func artworkScore(sizes string) int {
	side := 0
	for _, f := range strings.Fields(strings.ToLower(sizes)) {
		if f == "any" {
			side = max(side, 512)
			continue
		}
		wd, ht, ok := strings.Cut(f, "x")
		a, err1 := strconv.Atoi(wd)
		b, err2 := strconv.Atoi(ht)
		if ok && err1 == nil && err2 == nil && a > 0 && b > 0 && a < 1<<20 && b < 1<<20 {
			side = max(side, a, b)
		}
	}
	if side == 0 {
		side = 300
	}
	if side < 256 {
		return 1<<20 + (256 - side)
	}
	if side > 512 {
		return (side - 512) / 2 // downscaling looks better than upscaling
	}
	return 512 - side
}

func (w *Window) parseArtwork(c *Call, v js.Value) []map[string]string {
	o := v.Object()
	if o == nil {
		return nil
	}
	lv, err := o.Get(w.rt, "length")
	c.Check(err)
	n := int(w.toNum(lv))
	if n < 0 || n > 64 {
		n = 64
	}
	var out []map[string]string
	for i := 0; i < n; i++ {
		e, err := o.Get(w.rt, itoa64(int64(i)))
		c.Check(err)
		eo := e.Object()
		if eo == nil {
			continue
		}
		a := map[string]string{}
		for _, k := range []string{"src", "sizes", "type"} {
			x, err := eo.Get(w.rt, k)
			c.Check(err)
			if !x.IsUndefined() {
				a[k] = w.toStr(x)
			}
		}
		if a["src"] == "" {
			c.TypeError("Failed to construct 'MediaMetadata': Failed to read the 'src' property from 'MediaImage': Required member is undefined.")
		}
		if u, err := w.resolveURL(a["src"]); err == nil {
			a["src"] = u.String()
		}
		out = append(out, a)
	}
	return out
}

// sessionMedia returns the media element the session's controls act
// on: of those that played audibly, a playing one, else the one that
// played last (nil: none).
func (w *Window) sessionMedia() *mediaEl {
	if w.media == nil {
		return nil
	}
	var best *mediaEl
	w.media.each(func(m *mediaEl) {
		// Detached media (new Audio(url).play()) counts too; media
		// removed from its document is forgotten (mediaEl.removed).
		audible := !m.paused && !m.muted && m.volume > 0
		if audible && !m.sessionAudible {
			w.mediaSessionSeq++
			m.sessionSeq = w.mediaSessionSeq // started playing audibly
		}
		m.sessionAudible = audible
		if m.sessionSeq == 0 {
			return
		}
		switch {
		case best == nil:
			best = m
		case best.paused != m.paused:
			if !m.paused {
				best = m
			}
		case m.sessionSeq > best.sessionSeq:
			best = m
		}
	})
	return best
}

// mediaSessionUpdate reports the Media Session to the host when it
// changed.
func (w *Window) mediaSessionUpdate() {
	h, ok := w.host.(MediaSessionHost)
	if !ok {
		return
	}
	info := w.MediaSession()
	key := fmt.Sprintf("%#v", info)
	if info.HasPosition {
		// The position advances by itself: report it again only when
		// it jumps (a seek), not for playback going on.
		key = fmt.Sprintf("%q %q %q %q %v %.0f %s %v %v", info.Title, info.Artist, info.Album, info.Artwork, info.Actions, info.Duration, info.State, info.Rate, math.Round(info.Position))
	}
	if key == w.mediaSessionLast {
		return
	}
	w.mediaSessionLast = key
	h.MediaSessionChanged(info)
}

// MediaSession returns the window's media session now.
func (w *Window) MediaSession() MediaSessionInfo {
	var info MediaSessionInfo
	st := w.mediaSession
	m := w.sessionMedia()
	hasMeta := false
	if st != nil {
		if o := st.metadata.Object(); o != nil {
			if md, ok := o.Host().(*mediaMetadata); ok {
				hasMeta = true
				info.Title, info.Artist, info.Album = clip(md.title, maxSessionText), clip(md.artist, maxSessionText), clip(md.album, maxSessionText)
				info.Artwork = w.sessionArtwork(md.artwork)
			}
		}
	}
	switch {
	case m != nil && !m.paused && !m.endedPlayback():
		info.State = "playing"
	case m != nil:
		info.State = "paused"
	case hasMeta && st.state != "none":
		info.State = st.state // a page playing by other means (Web Audio)
	default:
		if st != nil {
			st.foldPos(false) // the time stopped does not count
		}
		return MediaSessionInfo{State: "none"}
	}
	if st != nil && hasMeta && st.state != "none" {
		info.State = st.state // the page's own word, when it gives one
	}
	if st != nil {
		for _, a := range sessionActions {
			if _, ok := st.handlers[a]; ok {
				info.Actions = append(info.Actions, a)
			}
		}
	}
	if m != nil {
		for _, a := range []string{"play", "pause", "seekbackward", "seekforward", "seekto", "stop"} {
			if !slices.Contains(info.Actions, a) {
				info.Actions = append(info.Actions, a)
			}
		}
	}
	slices.SortFunc(info.Actions, func(a, b string) int { return slices.Index(sessionActions, a) - slices.Index(sessionActions, b) })
	switch {
	case st != nil && st.hasPos:
		st.foldPos(info.State == "playing")
		info.HasPosition, info.Duration, info.Rate = true, st.dur, st.rate
		info.Position = math.Max(0, math.Min(st.pos, info.Duration))
	case m != nil && !math.IsNaN(m.duration) && !math.IsInf(m.duration, 0) && m.duration > 0:
		info.HasPosition, info.Duration, info.Rate = true, m.duration, m.rate
		info.Position = math.Max(0, math.Min(m.position(), m.duration))
	}
	if info.HasPosition && !(finite(info.Duration, info.Position, info.Rate) && info.Duration <= maxSessionSeconds &&
		math.Abs(info.Rate) <= 16) {
		// A live stream (infinite duration) or out of the controls'
		// range: no position.
		info.HasPosition, info.Duration, info.Position, info.Rate = false, 0, 0, 0
	}
	if info.State != "playing" {
		info.Rate = 0
	}
	return info
}

// maxSessionSeconds bounds the durations the controls get.
const maxSessionSeconds = 1e9

// sessionActions are the actions the OS controls know, in order.
var sessionActions = []string{"play", "pause", "previoustrack", "nexttrack", "seekbackward", "seekforward", "seekto", "skipad", "stop"}

// clip cuts s to at most n bytes, on a character boundary.
func clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "\uFFFD") // lone surrogates
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// MediaSessionAction runs a Media Session action handler (media keys);
// it reports false when the page set none (the engine then applies the
// default action to the active media element).
func (w *Window) MediaSessionAction(action string) bool {
	return w.MediaSessionActionAt(action, math.NaN())
}

// foldPos brings the setPositionState position to now and records
// whether it advances from here: a page that sets the position once
// and changes state later (a pause) keeps the time played since, while
// the time paused or with no session does not count. MediaSession
// calls it on every computation.
func (st *mediaSessionState) foldPos(playing bool) {
	now := time.Now()
	if st.hasPos && st.posPlaying {
		st.pos = math.Max(0, math.Min(st.pos+now.Sub(st.posAt).Seconds()*st.rate, st.dur))
	}
	st.posAt, st.posPlaying = now, playing
}

// HasMediaSessionHandler reports whether the page set a Media Session
// handler for action.
func (w *Window) HasMediaSessionHandler(action string) bool {
	st := w.mediaSession
	if st == nil {
		return false
	}
	_, ok := st.handlers[action]
	return ok
}

// MediaSessionActionAt is MediaSessionAction with the seekto action's
// time (seconds; NaN for other actions).
func (w *Window) MediaSessionActionAt(action string, seekTime float64) bool {
	st := w.mediaSession
	if st == nil {
		return false
	}
	h, ok := st.handlers[action]
	if !ok {
		return false
	}
	defer w.guard("MediaSessionAction", w.depth)
	w.mediaActionDepth++
	defer func() { w.mediaActionDepth-- }()
	d := w.rt.NewObject()
	_ = d.Set(w.rt, "action", Str(action))
	if action == "seekto" && !math.IsNaN(seekTime) {
		_ = d.Set(w.rt, "seekTime", js.Number(seekTime))
	}
	if _, err := w.rt.Call(h, js.Undefined, d.Value()); err != nil {
		w.reportException(err)
	}
	w.PerformMicrotaskCheckpoint()
	return true
}

// MediaSessionDefault applies an action the page has no handler for to
// the session's media element (sessionMedia), as the OS controls ask.
// It reports false when there is none or the action has no default.
func (w *Window) MediaSessionDefault(action string, seekTime float64) bool {
	m := w.sessionMedia()
	if m == nil {
		return false
	}
	switch action {
	case "play":
		w.MediaCommand(m.n, "play", 0)
	case "pause", "stop":
		w.MediaCommand(m.n, "pause", 0)
	case "seekbackward":
		w.MediaCommand(m.n, "seekby", -sessionSeekStep)
	case "seekforward":
		w.MediaCommand(m.n, "seekby", sessionSeekStep)
	case "seekto":
		if math.IsNaN(seekTime) || seekTime < 0 {
			return false
		}
		w.MediaCommand(m.n, "seek", seekTime)
	default:
		return false
	}
	return true
}

// sessionSeekStep is the default seek of seekbackward and seekforward
// (seconds), as Chromium's.
const sessionSeekStep = 10

var _ = strings.TrimSpace

// rtcContentTypeSupported answers mediaCapabilities for type "webrtc":
// the codec of contentType (a MIME type such as "video/H264", optionally
// with fmtp parameters: profile-level-id, packetization-mode, profile-id)
// must be one RTCRtpSender.getCapabilities (send) or
// RTCRtpReceiver.getCapabilities lists. Nothing is supported while WebRTC
// is off for the document.
func (w *Window) rtcContentTypeSupported(ct string, video, send bool) bool {
	if w.rtcState() == nil || len(ct) > 4096 {
		return false
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	kind := mstream.Audio
	if video {
		kind = mstream.Video
	}
	if !strings.HasPrefix(mt, kind.String()+"/") {
		return false
	}
	switch mt {
	case "video/rtx", "video/red", "video/ulpfec", "video/flexfec-03", "audio/red", "audio/cn", "audio/telephone-event":
		return false // not media codecs
	}
	for _, c := range w.rtcCaps(kind, send).Codecs { // the page's env: per-site hardware video policy
		if strings.EqualFold(c.MimeType, mt) && rtcFmtpMatches(mt, params, c.SDPFmtpLine) {
			return true
		}
	}
	return false
}

// rtcFmtpMatches reports whether the parameters of a "webrtc"
// contentType select the same codec as a capability's sdpFmtpLine
// (libwebrtc's IsSameCodec: H.264 profile and packetization mode, VP9
// and AV1 profile). Parameters the query leaves out match anything: a
// bare "video/H264" asks whether H.264 can be used at all.
func rtcFmtpMatches(mt string, want map[string]string, fmtp string) bool {
	have := map[string]string{}
	for _, kv := range strings.Split(fmtp, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
			have[strings.ToLower(k)] = strings.ToLower(v)
		}
	}
	same := func(k, def string, norm func(string) string) bool {
		w, ok := want[k]
		if !ok {
			return true
		}
		h, ok := have[k]
		if !ok {
			h = def
		}
		return norm(strings.ToLower(w)) == norm(h)
	}
	id := func(s string) string { return s }
	switch mt {
	case "video/h264":
		return same("packetization-mode", "0", id) && same("profile-level-id", "42000a", h264ProfileClass)
	case "video/vp9":
		return same("profile-id", "0", id)
	case "video/av1":
		return same("profile", "0", id)
	}
	return true
}

// h264ProfileClass maps a profile-level-id (6 hex digits) to its profile
// as libwebrtc names them ("" when invalid).
func h264ProfileClass(pli string) string {
	if len(pli) != 6 {
		return ""
	}
	var b [3]byte
	for i := range b {
		var v byte
		for _, ch := range pli[2*i : 2*i+2] {
			switch {
			case ch >= '0' && ch <= '9':
				v = v<<4 | byte(ch-'0')
			case ch >= 'a' && ch <= 'f':
				v = v<<4 | byte(ch-'a'+10)
			default:
				return ""
			}
		}
		b[i] = v
	}
	prof, cons := b[0], b[1]
	switch {
	case (prof == 0x42 || prof == 0x4d || prof == 0x58) && cons&0x40 != 0 && (prof == 0x42 || cons&0x80 != 0):
		return "constrained-baseline"
	case prof == 0x42:
		return "baseline"
	case prof == 0x4d:
		return "main"
	case prof == 0x64 && cons&0x0c == 0x0c:
		return "constrained-high"
	case prof == 0x64:
		return "high"
	case prof == 0xf4:
		return "high-444"
	}
	return ""
}
