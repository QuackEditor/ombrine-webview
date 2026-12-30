package proto

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"browser/tabproc/wire"
)

// MediaActions are the OS media controls' actions, by index (the
// MediaSession action bits, MediaAction.Action).
var MediaActions = []string{"play", "pause", "previoustrack", "nexttrack", "seekbackward", "seekforward", "seekto", "skipad", "stop"}

// MediaStates are MediaSession.State's values, by index.
var MediaStates = []string{"none", "paused", "playing"}

const (
	// MaxMediaText bounds a title, artist or album (bytes).
	MaxMediaText = 512
	// maxMediaSeconds bounds a duration or position (about 31 years).
	maxMediaSeconds = 1e9
	// MaxArtworkPNG bounds KMediaArtwork's PNG, and MaxArtworkSide its
	// sides: a tab sends a smaller image when one does not fit.
	MaxArtworkPNG  = 120 << 10
	MaxArtworkSide = 512
)

// MediaSession is the tab's media session for the OS controls. The
// browser names the site itself (the committed top-level document), so
// the tab sends none.
type MediaSession struct {
	Title, Artist, Album     string
	State                    string
	Actions                  []string
	Duration, Position, Rate float64
	HasPosition              bool
}

// Fit makes s decodable (the tab calls it before sending): valid,
// bounded text, a known state, known actions, and no position unless
// every number is finite and in range.
func (s MediaSession) Fit() MediaSession {
	fit := func(t string) string {
		t = strings.ToValidUTF8(t, "\uFFFD")
		if len(t) > MaxMediaText {
			n := MaxMediaText
			for n > 0 && !utf8.RuneStart(t[n]) {
				n--
			}
			t = t[:n]
		}
		return t
	}
	s.Title, s.Artist, s.Album = fit(s.Title), fit(s.Artist), fit(s.Album)
	if !slices.Contains(MediaStates, s.State) {
		s.State = "none"
	}
	s.Actions = slices.DeleteFunc(slices.Clone(s.Actions), func(a string) bool { return !slices.Contains(MediaActions, a) })
	ok := true
	for _, f := range []float64{s.Duration, s.Position, s.Rate} {
		ok = ok && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	if !ok || s.Duration < 0 || s.Duration > maxMediaSeconds || s.Position < 0 || s.Position > s.Duration || math.Abs(s.Rate) > 16 {
		s.HasPosition, s.Duration, s.Position, s.Rate = false, 0, 0, 0
	}
	return s
}

func (s MediaSession) Encode() []byte {
	var w wire.Writer
	w.Str(s.Title)
	w.Str(s.Artist)
	w.Str(s.Album)
	st := 0
	for i, v := range MediaStates {
		if v == s.State {
			st = i
		}
	}
	w.U8(uint8(st))
	var bits uint16
	for i, a := range MediaActions {
		for _, x := range s.Actions {
			if x == a {
				bits |= 1 << i
			}
		}
	}
	w.U16(bits)
	w.Bool(s.HasPosition)
	w.F64(s.Duration)
	w.F64(s.Position)
	w.F64(s.Rate)
	return w.Out()
}

func DecodeMediaSession(b []byte) (MediaSession, error) {
	r := wire.NewReader(b)
	s := MediaSession{Title: r.Str(MaxMediaText), Artist: r.Str(MaxMediaText), Album: r.Str(MaxMediaText)}
	st := r.U8()
	bits := r.U16()
	s.HasPosition = r.Bool()
	s.Duration, s.Position, s.Rate = r.F64(), r.F64(), r.F64()
	if r.Done() != nil || int(st) >= len(MediaStates) || bits>>len(MediaActions) != 0 {
		return MediaSession{}, ErrBad
	}
	for _, t := range []string{s.Title, s.Artist, s.Album} {
		if !utf8.ValidString(t) {
			return MediaSession{}, ErrBad
		}
	}
	for _, f := range []float64{s.Duration, s.Position, s.Rate} {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return MediaSession{}, ErrBad
		}
	}
	if s.Duration < 0 || s.Duration > maxMediaSeconds || s.Position < 0 || s.Position > s.Duration || math.Abs(s.Rate) > 16 {
		if s.HasPosition {
			return MediaSession{}, ErrBad
		}
		s.Duration, s.Position, s.Rate = 0, 0, 0
	}
	s.State = MediaStates[st]
	for i, a := range MediaActions {
		if bits&(1<<i) != 0 {
			s.Actions = append(s.Actions, a)
		}
	}
	return s, nil
}

// MediaAction is an action of the OS controls for the tab: Action is
// an index of MediaActions; Seek the seekto time in seconds.
type MediaAction struct {
	Action uint8
	Seek   float64
}

func (a MediaAction) Encode() []byte {
	var w wire.Writer
	w.U8(a.Action)
	w.F64(a.Seek)
	return w.Out()
}

func DecodeMediaAction(b []byte) (MediaAction, error) {
	r := wire.NewReader(b)
	a := MediaAction{Action: r.U8(), Seek: r.F64()}
	if r.Done() != nil || int(a.Action) >= len(MediaActions) || math.IsInf(a.Seek, 0) || (!math.IsNaN(a.Seek) && (a.Seek < 0 || a.Seek > maxMediaSeconds)) {
		return MediaAction{}, ErrBad
	}
	return a, nil
}
