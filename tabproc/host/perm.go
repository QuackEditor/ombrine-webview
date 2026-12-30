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

	"browser/netload"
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
	gen      uint64        // counts top-level documents
	commit   time.Time     // the last commit: older input allows no prompt
	closed   bool          // the tab ended: nothing more is shown
	cancel   chan struct{} // closed when the top-level document changes
	locGrant locGrant      // location allowed for one document only
	locAsked broker.DocID  // a document that refused location: its next prompt needs the user's input
	changed  chan struct{} // closed when decisions or the document change (location.go)
	streams  chan struct{} // position streams (location.go)
	live     map[uint64]liveNotify
	tokens   float64
	refilled time.Time
}

type locGrant struct {
	ok      bool
	precise bool
	doc     broker.DocID // the committed top-level document granted
}

type liveNotify struct {
	id  uint64 // the browser's
	tag string
}

// topSite returns the committed top-level document if it is a secure
// http(s) document with an origin (permissions are for secure contexts).
func (t *Tab) topSite() (broker.Doc, bool) {
	top, ok := t.net.Docs.Top()
	if !ok || top.Origin == "" || top.URL == nil || top.URL.Scheme != "http" && top.URL.Scheme != "https" || !netload.IsPotentiallyTrustworthy(top.URL) {
		return broker.Doc{}, false
	}
	return top, true
}

// currentSite returns the committed top-level document with its
// generation; call it, then check the generation is still current under
// perm.mu: a request seen with one document is never served for the
// next (a commit of the document returned here, still running, ends
// what is registered then).
func (t *Tab) currentSite() (broker.Doc, uint64, bool) {
	t.perm.mu.Lock()
	gen := t.perm.gen
	t.perm.mu.Unlock()
	top, ok := t.topSite()
	return top, gen, ok
}

// RefreshPermissions tells the tab its site's stored decisions again,
// after the user changed them (Settings, site information).
func (t *Tab) RefreshPermissions() {
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if top, ok := t.topSite(); ok && t.o.LocationDecision != nil {
		if d, _ := t.o.LocationDecision(top.Origin); d == proto.DecisionBlock {
			t.perm.mu.Lock()
			t.perm.locGrant = locGrant{} // a block ends a grant for the document
			t.perm.mu.Unlock()
		}
	}
	t.captureRefresh()  // capture.go
	t.autoplayRefresh() // autoplay.go
	t.perm.mu.Lock()
	t.permChangedLocked()
	t.perm.mu.Unlock()
	t.sendPermState()
}

// sendPermState sends the committed site's decisions (under stateMu, so
// they follow commits in order).
func (t *Tab) sendPermState() {
	var st proto.PermState
	if top, ok := t.topSite(); ok && t.o.PermState != nil {
		st = t.o.PermState(top.Origin)
		st.Origin = top.Origin
	}
	if top, ok := t.net.Docs.Top(); ok {
		st.Autoplay = t.autoplayOf(top) // autoplay.go
	}
	t.permSeq++ // under stateMu, as for a document's head
	st.Seq = t.permSeq
	t.mux.Notify(proto.KPermState, st.Encode())
}

// permCommitted runs on each commit (under stateMu): prompts of the old
// document end, its notifications close, and the tab learns the new
// site's stored decisions.
func (t *Tab) permCommitted() {
	t.clipReset()        // the last paste was for the old document (clipboard.go)
	t.captureCommitted() // its devices close (capture.go)
	t.perm.mu.Lock()
	t.perm.gen++
	t.perm.commit = time.Now()
	t.perm.locGrant = locGrant{}
	t.permChangedLocked()
	if t.perm.cancel != nil {
		close(t.perm.cancel)
		t.perm.cancel = nil
	}
	live := t.perm.live
	t.perm.live = nil
	t.perm.mu.Unlock()
	// After the commit time moved: a grant racing with this needs a
	// click in the new document (pointerlock.go).
	t.endPointerLock(false)
	t.endFullscreen(false)
	t.endMenusLocked() // menu.go; OnCommit holds t.stateMu
	if t.o.OnNotifyClose != nil {
		for _, n := range live {
			t.o.OnNotifyClose(n.id)
		}
	}
	t.sendPermState()
}

// permRequest answers a KPermRequest: refused at once unless the claimed
// origin is the committed top-level origin's, no other prompt is shown,
// the tab is shown, and the user clicked or pressed a key in this
// document within activationWindow (one prompt per activation). A
// location prompt needs no input, as on the web, unless this document's
// last one was refused.
func (t *Tab) permRequest(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodePermRequest(m.Payload)
	if err != nil {
		t.fail(err)
		return
	}
	refuse := func() { r.Reply(proto.KPermRequest, proto.PermResult{Dismissed: true}.Encode()) }
	top, gen0, ok := t.currentSite()
	if !ok || q.Origin != top.Origin || t.o.OnPermission == nil || t.hidden.Load() {
		refuse()
		return
	}
	last := t.lastActivation()
	fresh := !last.IsZero() && time.Since(last) <= activationWindow
	t.perm.mu.Lock()
	needInput := q.Kind != proto.PermLocation || t.perm.locAsked == top.ID
	if t.perm.busy || t.perm.closed || t.perm.gen != gen0 || needInput && (!fresh || !last.After(t.perm.used) || !last.After(t.perm.commit)) {
		t.perm.mu.Unlock()
		refuse()
		return
	}
	t.perm.busy = true
	if needInput {
		t.perm.used = last
	}
	if t.perm.cancel == nil {
		t.perm.cancel = make(chan struct{})
	}
	gone, gen := t.perm.cancel, t.perm.gen
	t.perm.mu.Unlock()
	q.Origin = top.Origin
	go func() {
		// Not busy before the reply: the tab may ask again as soon as
		// it has it (a prompt withdrawn while hidden asks when shown).
		idle := sync.OnceFunc(func() {
			t.perm.mu.Lock()
			t.perm.busy = false
			t.perm.mu.Unlock()
		})
		defer idle()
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
		canceled := false
		select {
		case <-cancel:
			// The document went away, or the tab withdrew the prompt
			// (hidden: it asks again when shown).
			res, canceled = proto.PermResult{Dismissed: true}, true
		default:
		}
		if q.Kind == proto.PermLocation {
			now, ok := t.topSite()
			t.perm.mu.Lock()
			if t.perm.gen == gen && ok && now.ID == top.ID {
				switch {
				case res.Allow && !res.Remember:
					t.perm.locGrant = locGrant{ok: true, precise: res.Precise, doc: top.ID}
				case !res.Allow:
					t.perm.locGrant = locGrant{}
					if !canceled {
						t.perm.locAsked = top.ID
					}
				}
				t.permChangedLocked()
			}
			t.perm.mu.Unlock()
			// The browser coarsens what it sends; the tab learns stored
			// decisions on commits.
			res.Precise, res.Remember = res.Allow, false
		}
		idle()
		r.Reply(proto.KPermRequest, res.Encode())
	}()
}

// cleanText removes control and format characters (bidirectional
// controls among them) and keeps at most max runes; a line break stays
// if lines, else becomes a space.
func cleanText(s string, max int, lines bool) string {
	var b strings.Builder
	n := 0
	for _, c := range s {
		if n >= max {
			break
		}
		if c == utf8.RuneError || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || c >= 0xFFF9 && c <= 0xFFFB {
			switch {
			case c == '\n' && lines:
				b.WriteByte('\n')
				n++
			case c == '\n' || c == '\t':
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
	top, gen0, ok := t.currentSite()
	if !ok || n.Origin != top.Origin || t.o.OnNotify == nil {
		failed()
		return
	}
	t.perm.mu.Lock()
	if t.perm.closed || t.perm.gen != gen0 {
		t.perm.mu.Unlock()
		failed()
		return
	}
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
	n.Tag = cleanText(n.Tag, 256, false)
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
	n.Title, n.Body = cleanText(n.Title, 200, false), cleanText(n.Body, 1000, true)
	if n.Dir != "ltr" && n.Dir != "rtl" {
		n.Dir = "auto"
	}
	n.Lang = cleanText(n.Lang, 35, false)
	t.o.OnNotify(n, func(ev uint8) { t.notifyEvent(tabID, id, ev) })
	// A commit or the tab's end may have closed it while it was being
	// shown (before the UI had it): close it again now.
	t.perm.mu.Lock()
	l, still := t.perm.live[tabID]
	still = still && l.id == id
	t.perm.mu.Unlock()
	if !still && t.o.OnNotifyClose != nil {
		t.o.OnNotifyClose(id)
	}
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
	t.perm.closed = true
	live := t.perm.live
	t.perm.live = nil
	t.perm.mu.Unlock()
	if t.o.OnNotifyClose != nil {
		for _, n := range live {
			t.o.OnNotifyClose(n.id)
		}
	}
}
