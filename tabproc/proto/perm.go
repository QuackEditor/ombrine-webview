package proto

// Permissions of a tab's page (docs/tab-isolation.md, "Permissions in
// tab processes"): prompts, the stored decisions of the committed site,
// notifications.

import "browser/tabproc/wire"

// Permission kinds of a PermRequest.
const (
	PermNotifications = 1 + iota
	PermClipboardRead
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
// prompt was closed without a choice).
type PermResult struct{ Allow, Dismissed bool }

func (p PermResult) Encode() []byte {
	var w wire.Writer
	w.Bool(p.Allow)
	w.Bool(p.Dismissed)
	return w.Out()
}

func DecodePermResult(b []byte) (PermResult, error) {
	r := wire.NewReader(b)
	p := PermResult{Allow: r.Bool(), Dismissed: r.Bool()}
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

// PermState is what the profile stores for the committed top-level
// origin (Origin "": none, an opaque or local document).
type PermState struct {
	Origin                       string
	Notifications, ClipboardRead uint8 // Decision*
}

func (s PermState) Encode() []byte {
	var w wire.Writer
	w.Str(clip(s.Origin, maxShort))
	w.U8(s.Notifications)
	w.U8(s.ClipboardRead)
	return w.Out()
}

func DecodePermState(b []byte) (PermState, error) {
	r := wire.NewReader(b)
	s := PermState{Origin: r.Str(maxShort), Notifications: r.U8(), ClipboardRead: r.U8()}
	if r.Done() != nil || s.Notifications > DecisionBlock || s.ClipboardRead > DecisionBlock {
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
