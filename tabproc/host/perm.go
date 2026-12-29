package host

// Permission prompts and notifications of a tab's page (docs/tab-
// isolation.md, "Permissions in tab processes"). The tab's requests are
// claims: a prompt or a notification is for the committed top-level
// document's origin only (as the engine allows them), after the user's
// input the browser delivered, and the UI decides from the profile.

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	maxLiveNotify = 8                     // a tab's open notifications (the oldest closes)
	notifyBurst   = 4                     // notifications at once
	notifyRefill  = 2 * time.Second       // then one per refill
	notifyIDBase  = uint64(1)<<62 + 1<<58 // browser IDs apart from in-process pages' (engine)
)

var notifyIDs atomic.Uint64

// Notification is one a tab's page shows: Origin is the committed
// top-level origin, ID the browser's own, text cleaned.
type Notification = proto.Notification

// permState is the browser's record of a tab's prompts and notifications.
type permState struct {
	mu       sync.Mutex
	busy     bool          // a prompt is shown (one at a time)
	used     time.Time     // the activation the last prompt used
	cancel   chan struct{} // closed when the top-level document changes
	live     map[uint64]liveNotify
	tokens   float64
	refilled time.Time
}

type liveNotify struct {
	id  uint64 // the browser's
	tag string
}

// topSite returns the committed top-level document if it is an http(s)
// document with an origin.
func (t *Tab) topSite() (broker.Doc, bool) {
	top, ok := t.net.Docs.Top()
	if !ok || top.Origin == "" || top.URL == nil || top.URL.Scheme != "http" && top.URL.Scheme != "https" {
		return broker.Doc{}, false
	}
	return top, true
}

// permCommitted runs on each commit (under stateMu): prompts of the old
// document end, its notifications close, and the tab learns the new
// site's stored decisions.
func (t *Tab) permCommitted() {
	t.clipReset() // the last paste was for the old document (clipboard.go)
	t.perm.mu.Lock()
	if t.perm.cancel != nil {
		close(t.perm.cancel)
		t.perm.cancel = nil
	}
	live := t.perm.live
	t.perm.live = nil
	t.perm.mu.Unlock()
	if t.o.OnNotifyClose != nil {
		for _, n := range live {
			t.o.OnNotifyClose(n.id)
		}
	}
	var st proto.PermState
	if top, ok := t.topSite(); ok && t.o.PermState != nil {
		st = t.o.PermState(top.Origin)
		st.Origin = top.Origin
	}
	t.mux.Notify(proto.KPermState, st.Encode())
}

// permRequest answers a KPermRequest: refused at once unless the claimed
// origin is the committed top-level origin's, the user clicked or
// pressed a key within activationWindow (one prompt per activation),
// and no other prompt is shown.
func (t *Tab) permRequest(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodePermRequest(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	refuse := func() { r.Reply(proto.KPermRequest, proto.PermResult{Dismissed: true}.Encode()) }
	top, ok := t.topSite()
	last := t.lastActivation()
	if !ok || q.Origin != top.Origin || t.o.OnPermission == nil || last.IsZero() || time.Since(last) > activationWindow {
		refuse()
		return
	}
	t.perm.mu.Lock()
	if t.perm.busy || !last.After(t.perm.used) {
		t.perm.mu.Unlock()
		refuse()
		return
	}
	t.perm.busy, t.perm.used = true, last
	if t.perm.cancel == nil {
		t.perm.cancel = make(chan struct{})
	}
	gone := t.perm.cancel
	t.perm.mu.Unlock()
	q.Origin = top.Origin
	go func() {
		defer func() {
			t.perm.mu.Lock()
			t.perm.busy = false
			t.perm.mu.Unlock()
		}()
		cancel := make(chan struct{})
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			select {
			case <-r.Canceled():
			case <-gone:
			case <-t.proc.Done():
			case <-stop:
				return
			}
			close(cancel)
		}()
		res := t.o.OnPermission(q, cancel)
		select {
		case <-gone:
			res = proto.PermResult{Dismissed: true} // the document went away
		default:
		}
		r.Reply(proto.KPermRequest, res.Encode())
	}()
}

// cleanText removes control and bidirectional override characters and
// keeps at most max runes.
func cleanText(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, c := range s {
		if n >= max {
			break
		}
		if c == utf8.RuneError || unicode.IsControl(c) || c >= 0x202A && c <= 0x202E || c >= 0x2066 && c <= 0x2069 || c == 0x200E || c == 0x200F {
			if c == '\n' || c == '\t' {
				b.WriteByte(' ')
				n++
			}
			continue
		}
		b.WriteRune(c)
		n++
	}
	return b.String()
}

// notify shows a KNotify for the committed top-level origin, within the
// browser's rate limits.
func (t *Tab) notify(m wire.Msg) {
	n, err := proto.DecodeNotification(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	tabID := n.ID
	failed := func() {
		t.mux.Notify(proto.KNotifyEvent, proto.NotifyEvent{ID: tabID, Event: proto.NotifyFailed}.Encode())
	}
	top, ok := t.topSite()
	if !ok || n.Origin != top.Origin || t.o.OnNotify == nil {
		failed()
		return
	}
	t.perm.mu.Lock()
	now := time.Now()
	if t.perm.refilled.IsZero() {
		t.perm.tokens, t.perm.refilled = notifyBurst, now
	}
	t.perm.tokens = min(notifyBurst, t.perm.tokens+float64(now.Sub(t.perm.refilled))/float64(notifyRefill))
	t.perm.refilled = now
	if t.perm.tokens < 1 {
		t.perm.mu.Unlock()
		failed()
		return
	}
	t.perm.tokens--
	if t.perm.live == nil {
		t.perm.live = map[uint64]liveNotify{}
	}
	var closing []uint64
	if old, dup := t.perm.live[tabID]; dup {
		closing = append(closing, old.id)
		delete(t.perm.live, tabID)
	}
	n.Tag = cleanText(n.Tag, 256)
	for id, l := range t.perm.live {
		if n.Tag != "" && l.tag == n.Tag {
			closing = append(closing, l.id) // a tag replaces its notification
			delete(t.perm.live, id)
		}
	}
	for len(t.perm.live) >= maxLiveNotify {
		var oldest uint64
		for id, l := range t.perm.live {
			if oldest == 0 || l.id < t.perm.live[oldest].id {
				oldest = id
			}
		}
		closing = append(closing, t.perm.live[oldest].id)
		delete(t.perm.live, oldest)
	}
	id := notifyIDBase + notifyIDs.Add(1)
	t.perm.live[tabID] = liveNotify{id: id, tag: n.Tag}
	t.perm.mu.Unlock()
	if t.o.OnNotifyClose != nil {
		for _, c := range closing {
			t.o.OnNotifyClose(c)
		}
	}
	n.ID, n.Origin = id, top.Origin
	n.Title, n.Body = cleanText(n.Title, 200), cleanText(n.Body, 1000)
	if n.Dir != "ltr" && n.Dir != "rtl" {
		n.Dir = "auto"
	}
	n.Lang = cleanText(n.Lang, 35)
	t.o.OnNotify(n, func(ev uint8) { t.notifyEvent(tabID, id, ev) })
}

// notifyEvent passes an event of a shown notification to the tab, if it
// is still the tab's.
func (t *Tab) notifyEvent(tabID, id uint64, ev uint8) {
	t.perm.mu.Lock()
	l, ok := t.perm.live[tabID]
	ok = ok && l.id == id
	if ok && (ev == proto.NotifyClosed || ev == proto.NotifyFailed) {
		delete(t.perm.live, tabID)
	}
	t.perm.mu.Unlock()
	if !ok {
		return
	}
	if ev == proto.NotifyClicked {
		// The user's click: transient activation, as for an
		// in-process page (window.focus, a new tab).
		t.act.mu.Lock()
		t.act.last, t.act.consumed = time.Now(), false
		t.act.mu.Unlock()
	}
	t.mux.Notify(proto.KNotifyEvent, proto.NotifyEvent{ID: tabID, Event: ev}.Encode())
}

// notifyClose closes a notification the tab showed.
func (t *Tab) notifyClose(m wire.Msg) {
	tabID, err := proto.DecodeID(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	t.perm.mu.Lock()
	l, ok := t.perm.live[tabID]
	delete(t.perm.live, tabID)
	t.perm.mu.Unlock()
	if ok && t.o.OnNotifyClose != nil {
		t.o.OnNotifyClose(l.id)
	}
}

// closeNotifications closes the tab's open notifications (the tab
// ended).
func (t *Tab) closeNotifications() {
	t.perm.mu.Lock()
	live := t.perm.live
	t.perm.live = nil
	t.perm.mu.Unlock()
	if t.o.OnNotifyClose != nil {
		for _, n := range live {
			t.o.OnNotifyClose(n.id)
		}
	}
}
