package proto

// Permissions of a tab's page (docs/tab-isolation.md, "Permissions in
// tab processes"): prompts, the stored decisions of the committed site,
// notifications.

import "browser/tabproc/wire"

// Permission kinds of a PermRequest.
const (
	PermNotifications = 1 + iota
	PermClipboardRead
	PermLocation
	permEnd
)

// PermRequest asks the browser to prompt for one permission.
type PermRequest struct {
	Kind   uint8
	Origin string // the requesting document's serialized origin (a claim)
}

func (q PermRequest) Encode() []byte {
	var w wire.Writer
	w.U8(q.Kind)
	w.Str(clip(q.Origin, maxShort))
	return w.Out()
}

func DecodePermRequest(b []byte) (PermRequest, error) {
	r := wire.NewReader(b)
	q := PermRequest{Kind: r.U8(), Origin: r.Str(maxShort)}
	if r.Done() != nil || q.Kind == 0 || q.Kind >= permEnd {
		return PermRequest{}, ErrBad
	}
	return q, nil
}

// PermResult is the user's answer: Allow, or a refusal (Dismissed: the
// prompt was closed without a choice). For location, Precise and
// Remember (else for this document only); the tab always gets Precise
// (the browser coarsens the positions it sends) and no Remember (it
// learns stored decisions from PermState).
type PermResult struct{ Allow, Dismissed, Precise, Remember bool }

func (p PermResult) Encode() []byte {
	var w wire.Writer
	w.Bool(p.Allow)
	w.Bool(p.Dismissed)
	w.Bool(p.Precise)
	w.Bool(p.Remember)
	return w.Out()
}

func DecodePermResult(b []byte) (PermResult, error) {
	r := wire.NewReader(b)
	p := PermResult{Allow: r.Bool(), Dismissed: r.Bool(), Precise: r.Bool(), Remember: r.Bool()}
	if r.Done() != nil || p.Allow && p.Dismissed {
		return PermResult{}, ErrBad
	}
	return p, nil
}

// Stored decisions (profile.Toggle).
const (
	DecisionAsk = iota
	DecisionAllow
	DecisionBlock
)

// Autoplay settings (engine.AutoplayMode): AutoplayUnset leaves the
// engine's own (Chromium's policy).
const (
	AutoplayUnset = iota
	AutoplayAllow
	AutoplayStandard
	AutoplayBlockAudio
	AutoplayBlockAll
)

// PermState is what the profile stores for the committed top-level
// origin (Origin "": none, an opaque or local document).
type PermState struct {
	Origin                                                     string
	Notifications, ClipboardRead, Location, Camera, Microphone uint8 // Decision*
	// Autoplay is the Autoplay setting for the committed top-level
	// document (Autoplay*), also for one without permissions (Origin "").
	Autoplay uint8
	// Seq orders the states the browser sends (after a document's head
	// and as KPermState): the tab applies none older than the last.
	Seq uint64
}

func (s PermState) Encode() []byte {
	var w wire.Writer
	w.Str(clip(s.Origin, maxShort))
	w.U8(s.Notifications)
	w.U8(s.ClipboardRead)
	w.U8(s.Location)
	w.U8(s.Camera)
	w.U8(s.Microphone)
	w.U8(s.Autoplay)
	w.U64(s.Seq)
	return w.Out()
}

func DecodePermState(b []byte) (PermState, error) {
	r := wire.NewReader(b)
	s := PermState{Origin: r.Str(maxShort), Notifications: r.U8(), ClipboardRead: r.U8(), Location: r.U8(), Camera: r.U8(), Microphone: r.U8(), Autoplay: r.U8(), Seq: r.U64()}
	if r.Done() != nil || max(s.Notifications, s.ClipboardRead, s.Location, s.Camera, s.Microphone) > DecisionBlock || s.Autoplay > AutoplayBlockAll {
		return PermState{}, ErrBad
	}
	return s, nil
}

// Notification limits (as the engine's).
const (
	MaxNotifyTitle = 200 * 4 // bytes: 200 runes
	MaxNotifyBody  = 1000 * 4
	maxNotifyTag   = 256 * 4
)

// Notification is one the page shows (engine.Notification).
type Notification struct {
	ID                         uint64 // the tab's
	Origin                     string // a claim
	Title, Body, Tag           string
	Lang, Dir                  string
	Silent, RequireInteraction bool
}

func (n Notification) Encode() []byte {
	var w wire.Writer
	w.U64(n.ID)
	w.Str(clip(n.Origin, maxShort))
	w.Str(clip(n.Title, MaxNotifyTitle))
	w.Str(clip(n.Body, MaxNotifyBody))
	w.Str(clip(n.Tag, maxNotifyTag))
	w.Str(clip(n.Lang, 64))
	w.Str(clip(n.Dir, 8))
	w.Bool(n.Silent)
	w.Bool(n.RequireInteraction)
	return w.Out()
}

func DecodeNotification(b []byte) (Notification, error) {
	r := wire.NewReader(b)
	n := Notification{ID: r.U64(), Origin: r.Str(maxShort), Title: r.Str(MaxNotifyTitle), Body: r.Str(MaxNotifyBody),
		Tag: r.Str(maxNotifyTag), Lang: r.Str(64), Dir: r.Str(8), Silent: r.Bool(), RequireInteraction: r.Bool()}
	if r.Done() != nil || n.ID == 0 {
		return Notification{}, ErrBad
	}
	return n, nil
}

// Notification events (engine.NotificationEvent).
const (
	NotifyShown = 1 + iota
	NotifyClicked
	NotifyClosed
	NotifyFailed
	notifyEnd
)

// NotifyEvent reports what happened to a notification of the tab.
type NotifyEvent struct {
	ID    uint64 // the tab's
	Event uint8
}

func (e NotifyEvent) Encode() []byte {
	var w wire.Writer
	w.U64(e.ID)
	w.U8(e.Event)
	return w.Out()
}

func DecodeNotifyEvent(b []byte) (NotifyEvent, error) {
	r := wire.NewReader(b)
	e := NotifyEvent{ID: r.U64(), Event: r.U8()}
	if r.Done() != nil || e.Event == 0 || e.Event >= notifyEnd {
		return NotifyEvent{}, ErrBad
	}
	return e, nil
}

// EncodeID and DecodeID carry KNotifyClose.
func EncodeID(id uint64) []byte {
	var w wire.Writer
	w.U64(id)
	return w.Out()
}

func DecodeID(b []byte) (uint64, error) {
	r := wire.NewReader(b)
	id := r.U64()
	if r.Done() != nil {
		return 0, ErrBad
	}
	return id, nil
}

// LocationStart asks for positions (KLocation): High for high accuracy.
type LocationStart struct{ High bool }

func (l LocationStart) Encode() []byte {
	var w wire.Writer
	w.Bool(l.High)
	return w.Out()
}

func DecodeLocationStart(b []byte) (LocationStart, error) {
	r := wire.NewReader(b)
	l := LocationStart{High: r.Bool()}
	if r.Done() != nil {
		return LocationStart{}, ErrBad
	}
	return l, nil
}

// LocationFix is one record of a KLocation stream, a position;
// optional measurements are NaN when unknown. The stream ends with the
// error LocationDenied or LocationUnavailable.
type LocationFix struct {
	Latitude, Longitude, Accuracy              float64
	Altitude, AltitudeAccuracy, Heading, Speed float64
	Timestamp                                  int64
}

// KLocation stream errors.
const (
	LocationDenied      = "location denied"
	LocationUnavailable = "location unavailable"
)

// LocationFixSize is the size of an encoded LocationFix.
const LocationFixSize = 8 * 8

func (f LocationFix) Encode() []byte {
	var w wire.Writer
	for _, v := range []float64{f.Latitude, f.Longitude, f.Accuracy, f.Altitude, f.AltitudeAccuracy, f.Heading, f.Speed} {
		w.F64(v)
	}
	w.U64(uint64(f.Timestamp))
	return w.Out()
}

func DecodeLocationFix(b []byte) (LocationFix, error) {
	if len(b) != LocationFixSize {
		return LocationFix{}, ErrBad
	}
	r := wire.NewReader(b)
	f := LocationFix{Latitude: r.F64(), Longitude: r.F64(), Accuracy: r.F64(), Altitude: r.F64(),
		AltitudeAccuracy: r.F64(), Heading: r.F64(), Speed: r.F64(), Timestamp: int64(r.U64())}
	if r.Done() != nil {
		return LocationFix{}, ErrBad
	}
	return f, nil
}

// HeadWithPerms, in the length before a fetch's response head, says
// that a PermState (its own length, then its encoding) follows the head:
// the committed top-level document's.
const HeadWithPerms = 1 << 31

// MaxPermState bounds an encoded PermState.
const MaxPermState = 512
