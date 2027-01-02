// Package mpris shows the browser's media session in the Linux and BSD
// desktops' media controls (GNOME's and KDE's media panels, the lock
// screen, media keys through the desktop) as an MPRIS 2 player on the
// D-Bus session bus.
//
// A Player owns the bus name org.mpris.MediaPlayer2.ombrine.instance<pid>_<n>
// only while there is a session to show, so an idle window lists no
// player. The bus connection is opened on the first session, off the
// caller's goroutine; nothing here blocks SetMediaSession.
//
// Method calls come from any program on the session bus. They can only
// do what the controls can (play, pause, seek, next, raise the window),
// which every program of the user's session can already do to the
// browser's window; arguments are checked and nothing they send
// reaches the page except an action and a bounded seek time.
package mpris

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"browser/internal/brand"
	"browser/platform/internal/dbus"
	"browser/platform/osmedia"
)

const (
	objPath     = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	rootIface   = "org.mpris.MediaPlayer2"
	playerIface = "org.mpris.MediaPlayer2.Player"
	propsIface  = "org.freedesktop.DBus.Properties"
	introIface  = "org.freedesktop.DBus.Introspectable"
	trackPrefix = "/org/ombrine/track/"
	noTrack     = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")

	// retryAfter spaces connection attempts after a failure.
	retryAfter = 30 * time.Second
	// seekedJump is how far the reported position may move from where
	// it would have advanced to before a Seeked signal goes out.
	seekedJump = 1.5
	// maxText bounds each string sent to the bus (the browser already
	// cuts the page's text at 512 bytes).
	maxText = 1024
	// maxSeek bounds seek times (seconds) passed to the page.
	maxSeek = 1e9
)

var instances atomic.Uint64

// Player is one window's MPRIS player. Its methods are safe for
// concurrent use.
type Player struct {
	dial func(context.Context) (*dbus.Conn, error)
	name string

	mu      sync.Mutex
	sess    osmedia.Session
	posAt   time.Time // when sess.Position was reported
	track   uint64    // the trackid's number; changes with the metadata
	handler func(action string, seekTime float64)
	closed  bool

	wake chan struct{} // the worker has state to publish
	done chan struct{} // closed by Close
	art  artFile       // artwork.go

	// Worker-only state.
	conn     *dbus.Conn
	failedAt time.Time
	owned    bool           // the bus name is ours
	emitted  map[string]any // Player properties last announced
	lastPos  float64        // position last reported, and when
	lastAt   time.Time
	lastPlay bool
	lastRate float64
	started  bool
}

// New returns a player for one window. It does nothing until the first
// SetMediaSession with a session.
func New() *Player {
	return newPlayer(func(ctx context.Context) (*dbus.Conn, error) { return dbus.SessionBus(ctx, nil) })
}

func newPlayer(dial func(context.Context) (*dbus.Conn, error)) *Player {
	return &Player{
		dial: dial,
		name: fmt.Sprintf("org.mpris.MediaPlayer2.ombrine.instance%d_%d", os.Getpid(), instances.Add(1)),
		sess: osmedia.Session{State: "none"},
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
	}
}

// SetMediaActionHandler implements osmedia.Controls.
func (p *Player) SetMediaActionHandler(h func(action string, seekTime float64)) {
	p.mu.Lock()
	p.handler = h
	p.mu.Unlock()
}

// SetMediaSession implements osmedia.Controls.
func (p *Player) SetMediaSession(s osmedia.Session) {
	s = clean(s)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if s.Title != p.sess.Title || s.Artist != p.sess.Artist || s.Album != p.sess.Album || p.track == 0 {
		p.track++
	}
	p.sess, p.posAt = s, time.Now()
	start := !p.started && s.State != "none"
	if start {
		p.started = true
	}
	p.mu.Unlock()
	if start {
		go p.run()
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Close releases the bus name and closes the connection.
func (p *Player) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.done)
		p.removeArt() // artwork.go
	}
	return nil
}

// clean makes the session safe to send: valid UTF-8 without NULs,
// bounded text, finite numbers, known state.
func clean(s osmedia.Session) osmedia.Session {
	s.Title, s.Artist, s.Album = text(s.Title), text(s.Artist), text(s.Album)
	switch s.State {
	case "playing", "paused":
	default:
		s.State = "none"
	}
	fin := func(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 && f <= maxSeek }
	if !s.HasPosition || !fin(s.Position) || !fin(s.Duration) || !fin(s.Rate) {
		s.HasPosition, s.Position, s.Duration = false, 0, 0
	}
	if !fin(s.Rate) || s.Rate == 0 {
		s.Rate = 1
	}
	s.Actions = slices.Clone(s.Actions)
	return s
}

func text(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD")
	if len(s) > maxText {
		n := maxText
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}

// run is the worker: it publishes each new state until Close.
func (p *Player) run() {
	defer func() {
		if p.conn != nil {
			p.conn.Close()
		}
	}()
	retry := time.NewTimer(time.Hour)
	retry.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-p.wake:
		case <-retry.C:
		}
		if !p.publish() {
			retry.Reset(retryAfter)
		}
	}
}

// publish brings the bus up to date; false asks for a retry later.
func (p *Player) publish() bool {
	p.mu.Lock()
	s, at := p.sess, p.posAt
	p.mu.Unlock()
	if s.State == "none" {
		if p.owned && p.conn != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			p.conn.Call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "ReleaseName", "s", p.name)
			cancel()
			p.owned = false
			p.emitted = nil
		}
		return true
	}
	if p.conn == nil || p.conn.Err() != nil {
		if p.conn != nil {
			p.conn.Close()
			p.conn, p.owned, p.emitted = nil, false, nil
		}
		if !p.failedAt.IsZero() && time.Since(p.failedAt) < retryAfter {
			return false
		}
		if err := p.connect(); err != nil {
			p.failedAt = time.Now()
			return false
		}
	}
	if !p.owned {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		code, err := p.conn.RequestName(ctx, p.name, 4) // do not queue
		cancel()
		if err != nil || (code != 1 && code != 4) {
			p.failedAt = time.Now()
			p.conn.Close()
			p.conn = nil
			return false
		}
		p.owned = true
	}
	props := p.playerProps(s, at)
	changed := map[string]dbus.Variant{}
	for k, v := range props {
		if k == "Position" {
			continue // never announced (MPRIS)
		}
		if old, ok := p.emitted[k]; !ok || !reflect.DeepEqual(old, v.Value) {
			changed[k] = v
		}
	}
	if p.emitted == nil {
		p.emitted = map[string]any{}
	}
	for k, v := range changed {
		p.emitted[k] = v.Value
	}
	if len(changed) > 0 {
		p.conn.Emit(objPath, propsIface, "PropertiesChanged", "sa{sv}as", playerIface, changed, []string{})
	}
	// A jump in the position (a seek) is announced with Seeked.
	playing := s.State == "playing"
	if s.HasPosition {
		want := p.lastPos
		if p.lastPlay {
			want += at.Sub(p.lastAt).Seconds() * p.lastRate
		}
		if !p.lastAt.IsZero() && math.Abs(want-s.Position) > seekedJump {
			p.conn.Emit(objPath, playerIface, "Seeked", "x", micros(s.Position))
		}
		p.lastPos, p.lastAt, p.lastPlay, p.lastRate = s.Position, at, playing, s.Rate
	} else {
		p.lastAt = time.Time{}
	}
	return true
}

func (p *Player) connect() error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c, err := p.dial(ctx)
	if err != nil {
		return err
	}
	for _, iface := range []string{rootIface, playerIface, propsIface, introIface} {
		if err := c.Export(objPath, iface, p.serve); err != nil {
			c.Close()
			return err
		}
	}
	p.conn, p.failedAt = c, time.Time{}
	return nil
}

func micros(sec float64) int64 { return int64(math.Round(sec * 1e6)) }

// position is the current position in seconds (it advances at the rate
// while playing).
func position(s osmedia.Session, at time.Time) float64 {
	if !s.HasPosition {
		return 0
	}
	pos := s.Position
	if s.State == "playing" {
		pos += time.Since(at).Seconds() * s.Rate
	}
	if s.Duration > 0 && pos > s.Duration {
		pos = s.Duration
	}
	return max(pos, 0)
}

func (p *Player) trackID() dbus.ObjectPath {
	return dbus.ObjectPath(fmt.Sprintf("%s%d", trackPrefix, p.track))
}

func rootProps() map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"CanQuit":             {Sig: "b", Value: false},
		"CanRaise":            {Sig: "b", Value: true},
		"CanSetFullscreen":    {Sig: "b", Value: false},
		"Fullscreen":          {Sig: "b", Value: false},
		"HasTrackList":        {Sig: "b", Value: false},
		"Identity":            {Sig: "s", Value: brand.Name},
		"DesktopEntry":        {Sig: "s", Value: brand.AppID},
		"SupportedUriSchemes": {Sig: "as", Value: []string{}},
		"SupportedMimeTypes":  {Sig: "as", Value: []string{}},
	}
}

// playerProps is the Player interface's properties for s (reported at
// at). The caller holds no lock; p.track is read under p.mu.
func (p *Player) playerProps(s osmedia.Session, at time.Time) map[string]dbus.Variant {
	p.mu.Lock()
	track := p.trackID()
	p.mu.Unlock()
	has := func(a string) bool { return slices.Contains(s.Actions, a) }
	status := "Stopped"
	switch s.State {
	case "playing":
		status = "Playing"
	case "paused":
		status = "Paused"
	}
	meta := map[string]dbus.Variant{
		"mpris:trackid": {Sig: "o", Value: track},
		"xesam:title":   {Sig: "s", Value: s.Title},
	}
	if s.Artist != "" {
		meta["xesam:artist"] = dbus.Variant{Sig: "as", Value: []string{s.Artist}}
	}
	if s.Album != "" {
		meta["xesam:album"] = dbus.Variant{Sig: "s", Value: s.Album}
	}
	if s.HasPosition && s.Duration > 0 {
		meta["mpris:length"] = dbus.Variant{Sig: "x", Value: micros(s.Duration)}
	}
	if u := p.artURL(s.Artwork); u != "" { // artwork.go
		meta["mpris:artUrl"] = dbus.Variant{Sig: "s", Value: u}
	}
	return map[string]dbus.Variant{
		"PlaybackStatus": {Sig: "s", Value: status},
		"Rate":           {Sig: "d", Value: s.Rate},
		"MinimumRate":    {Sig: "d", Value: 0.0625},
		"MaximumRate":    {Sig: "d", Value: 16.0},
		"Metadata":       {Sig: "a{sv}", Value: meta},
		"Volume":         {Sig: "d", Value: 1.0},
		"Position":       {Sig: "x", Value: micros(position(s, at))},
		"CanGoNext":      {Sig: "b", Value: has("nexttrack")},
		"CanGoPrevious":  {Sig: "b", Value: has("previoustrack")},
		"CanPlay":        {Sig: "b", Value: has("play")},
		"CanPause":       {Sig: "b", Value: has("pause")},
		"CanSeek":        {Sig: "b", Value: s.HasPosition && has("seekto") || has("seekforward") || has("seekbackward")},
		"CanControl":     {Sig: "b", Value: true},
	}
}

func (p *Player) snapshot() (osmedia.Session, time.Time, func(string, float64)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sess, p.posAt, p.handler
}

func errArgs(msg string) error { return dbus.NewError(dbus.ErrNameInvalidArgs, msg) }

// serve answers method calls to the player object (on the connection's
// dispatch goroutine).
func (p *Player) serve(m *dbus.Message) (dbus.Signature, []any, error) {
	s, at, h := p.snapshot()
	act := func(a string, seek float64) {
		if h != nil && (a == "focus" || slices.Contains(s.Actions, a)) {
			h(a, seek)
		}
	}
	str := func(i int) (string, bool) {
		if i >= len(m.Body) {
			return "", false
		}
		v, ok := m.Body[i].(string)
		return v, ok
	}
	switch m.Interface + "." + m.Member {
	case introIface + ".Introspect":
		return "s", []any{introspection}, nil
	case propsIface + ".Get":
		iface, ok1 := str(0)
		name, ok2 := str(1)
		if !ok1 || !ok2 {
			return "", nil, errArgs("Get(ss)")
		}
		props := p.props(iface, s, at)
		v, ok := props[name]
		if !ok {
			return "", nil, errArgs("no property " + text(name))
		}
		return "v", []any{v}, nil
	case propsIface + ".GetAll":
		iface, ok := str(0)
		if !ok {
			return "", nil, errArgs("GetAll(s)")
		}
		return "a{sv}", []any{p.props(iface, s, at)}, nil
	case propsIface + ".Set":
		return "", nil, dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", "read-only")
	case rootIface + ".Raise":
		act("focus", math.NaN())
	case rootIface + ".Quit":
	case playerIface + ".Play":
		act("play", math.NaN())
	case playerIface + ".Pause":
		act("pause", math.NaN())
	case playerIface + ".PlayPause":
		if s.State == "playing" {
			act("pause", math.NaN())
		} else {
			act("play", math.NaN())
		}
	case playerIface + ".Stop":
		if slices.Contains(s.Actions, "stop") {
			act("stop", math.NaN())
		} else {
			act("pause", math.NaN())
		}
	case playerIface + ".Next":
		act("nexttrack", math.NaN())
	case playerIface + ".Previous":
		act("previoustrack", math.NaN())
	case playerIface + ".Seek":
		if len(m.Body) != 1 {
			return "", nil, errArgs("Seek(x)")
		}
		off, ok := m.Body[0].(int64)
		if !ok {
			return "", nil, errArgs("Seek(x)")
		}
		d := float64(off) / 1e6
		switch {
		case s.HasPosition && slices.Contains(s.Actions, "seekto"):
			to := position(s, at) + d
			if s.Duration > 0 {
				to = min(to, s.Duration)
			}
			act("seekto", min(max(to, 0), maxSeek))
		case d > 0:
			act("seekforward", math.NaN())
		case d < 0:
			act("seekbackward", math.NaN())
		}
	case playerIface + ".SetPosition":
		if len(m.Body) != 2 {
			return "", nil, errArgs("SetPosition(ox)")
		}
		id, ok1 := m.Body[0].(dbus.ObjectPath)
		pos, ok2 := m.Body[1].(int64)
		if !ok1 || !ok2 {
			return "", nil, errArgs("SetPosition(ox)")
		}
		p.mu.Lock()
		cur := p.trackID()
		p.mu.Unlock()
		to := float64(pos) / 1e6
		if id != cur || !s.HasPosition || to < 0 || (s.Duration > 0 && to > s.Duration) || to > maxSeek {
			return "", nil, nil // ignored (MPRIS)
		}
		act("seekto", to)
	case playerIface + ".OpenUri":
		return "", nil, dbus.NewError("org.mpris.MediaPlayer2.Error.NotSupported", "not supported")
	default:
		return "", nil, dbus.NewError(dbus.ErrNameUnknownMethod, "unknown method")
	}
	return "", nil, nil
}

func (p *Player) props(iface string, s osmedia.Session, at time.Time) map[string]dbus.Variant {
	switch iface {
	case rootIface:
		return rootProps()
	case playerIface:
		return p.playerProps(s, at)
	}
	return map[string]dbus.Variant{}
}

const introspection = `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
 <interface name="org.freedesktop.DBus.Introspectable">
  <method name="Introspect"><arg name="xml" type="s" direction="out"/></method>
 </interface>
 <interface name="org.freedesktop.DBus.Properties">
  <method name="Get"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="out"/></method>
  <method name="GetAll"><arg type="s" direction="in"/><arg type="a{sv}" direction="out"/></method>
  <method name="Set"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="in"/></method>
  <signal name="PropertiesChanged"><arg type="s"/><arg type="a{sv}"/><arg type="as"/></signal>
 </interface>
 <interface name="org.mpris.MediaPlayer2">
  <method name="Raise"/><method name="Quit"/>
  <property name="CanQuit" type="b" access="read"/>
  <property name="CanRaise" type="b" access="read"/>
  <property name="CanSetFullscreen" type="b" access="read"/>
  <property name="Fullscreen" type="b" access="read"/>
  <property name="HasTrackList" type="b" access="read"/>
  <property name="Identity" type="s" access="read"/>
  <property name="DesktopEntry" type="s" access="read"/>
  <property name="SupportedUriSchemes" type="as" access="read"/>
  <property name="SupportedMimeTypes" type="as" access="read"/>
 </interface>
 <interface name="org.mpris.MediaPlayer2.Player">
  <method name="Next"/><method name="Previous"/><method name="Pause"/>
  <method name="PlayPause"/><method name="Stop"/><method name="Play"/>
  <method name="Seek"><arg name="Offset" type="x" direction="in"/></method>
  <method name="SetPosition"><arg name="TrackId" type="o" direction="in"/><arg name="Position" type="x" direction="in"/></method>
  <method name="OpenUri"><arg name="Uri" type="s" direction="in"/></method>
  <signal name="Seeked"><arg name="Position" type="x"/></signal>
  <property name="PlaybackStatus" type="s" access="read"/>
  <property name="Rate" type="d" access="read"/>
  <property name="MinimumRate" type="d" access="read"/>
  <property name="MaximumRate" type="d" access="read"/>
  <property name="Metadata" type="a{sv}" access="read"/>
  <property name="Volume" type="d" access="read"/>
  <property name="Position" type="x" access="read"/>
  <property name="CanGoNext" type="b" access="read"/>
  <property name="CanGoPrevious" type="b" access="read"/>
  <property name="CanPlay" type="b" access="read"/>
  <property name="CanPause" type="b" access="read"/>
  <property name="CanSeek" type="b" access="read"/>
  <property name="CanControl" type="b" access="read"/>
 </interface>
</node>`
