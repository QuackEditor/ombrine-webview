package host

// Camera, microphone and screen capture for a tab's page
// (docs/tab-isolation.md, "Permissions in tab processes"). The browser
// opens the devices: the tab knows them by handles, asks the browser to
// prompt (the browser builds the prompt from its own device list), and
// gets frames and samples only for devices the committed top-level
// document may use (stored allow for its origin, or the user's choice in
// a prompt for that document). A new document, Stop in the indicators
// or a block in Settings closes them.

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	maxCaptureSessions  = 8
	captureWriteTimeout = 5 * time.Second
	// captureOpenTimeout bounds the system's permission dialog and
	// opening a device.
	captureOpenTimeout = 60 * time.Second
)

// CapturePrompt is a capture prompt to show (Options.OnCapturePrompt):
// the devices are the browser's own (DeviceInfo.ID is the handle the
// decision names).
type CapturePrompt struct {
	Origin                string
	Camera, Microphone    bool
	Cameras, Microphones  []platform.DeviceInfo
	Display, DisplayAudio bool
	MonitorAllowed        bool // whole screens may be offered
	SelfAllowed           bool // "this tab" may be offered
	CanRemember           bool
}

// CaptureChoice is the user's answer to a CapturePrompt. Camera and
// Microphone name handles; DisplayID is the chosen source's ID ("" with
// DisplayPicker: the system's picker, opened when the page opens it;
// DisplayTab: this tab, which the page captures itself).
type CaptureChoice struct {
	Allow, Dismissed, Remember bool
	Camera, Microphone         string
	DisplayID                  string
	DisplayKind                platform.DisplayKind
	DisplayPicker, DisplayTab  bool
	DisplayAudio               bool
}

// CaptureLive is what the tab captures now, for the indicators: the
// browser's own count of the devices it opened for it.
type CaptureLive struct {
	Camera, Microphone, Screen bool
	Surface                    string // "monitor" or "window" while Screen
	// CameraBlocked, MicrophoneBlocked: a request of this document was
	// refused by a block (stored, or chosen in the browser's prompt):
	// the address bar offers to undo it.
	CameraBlocked, MicrophoneBlocked bool
	Origin                           string
}

type displayGrant struct {
	id     string
	kind   platform.DisplayKind
	picker bool
}

// captureGrant is what the user chose in the document's prompts. Camera
// and microphone are granted by kind for the document's visit, as in
// one process (a page may switch devices); a screen opens once.
type captureGrant struct {
	doc                broker.DocID
	camera, microphone bool
	display            *displayGrant
}

type session struct {
	kind  platform.DeviceKind // VideoInput, AudioInput; 0: display
	close func()
	doc   broker.DocID
	disp  platform.DisplayKind
}

type captState struct {
	mu       sync.Mutex
	handles  map[string]string // handle -> system ID
	byID     map[string]string
	groups   map[string]string // system group -> handle-like ID
	grant    captureGrant
	asked    map[platform.DeviceKind]broker.DocID // a document refused: its next prompt needs input
	sessions map[*session]bool
	live     CaptureLive
	watching bool
	// Stop and commits advance the epochs: an open started before
	// (still in the system's open or picker) is refused when it returns.
	mediaEpoch, displayEpoch uint64
	// seen are the stored decisions last seen for seenDoc: a change
	// away from allow ends that kind's grant (as in one process).
	seenDoc          broker.DocID
	seenCam, seenMic uint8
	// blocked: a request of blockedDoc was refused by a block.
	blockedDoc             broker.DocID
	blockedCam, blockedMic bool
	// selfDoc captures this tab (its own rendering: the tab reports it,
	// for the indicators).
	selfDoc broker.DocID
	streams chan struct{} // stream slots of capture sessions
}

func newHandle() string {
	var b [12]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// handleOf returns the tab's handle of a system device ID (cs.mu held).
func (cs *captState) handleOf(id string) string {
	if h, ok := cs.byID[id]; ok {
		return h
	}
	if cs.handles == nil {
		cs.handles, cs.byID = map[string]string{}, map[string]string{}
	}
	if len(cs.handles) >= 1024 {
		return "" // a system with that many devices gets no more handles
	}
	h := newHandle()
	cs.handles[h], cs.byID[id] = id, h
	return h
}

func (cs *captState) groupOf(g string) string {
	if g == "" {
		return ""
	}
	if cs.groups == nil {
		cs.groups = map[string]string{}
	}
	if h, ok := cs.groups[g]; ok {
		return h
	}
	if len(cs.groups) >= 1024 {
		return ""
	}
	h := newHandle()
	cs.groups[g] = h
	return h
}

// mediaAllowed reports whether the committed document doc may open a
// device of kind: a stored allow for its origin, or the user's choice
// in a prompt for that document; and no Stop since epoch.
func (t *Tab) mediaAllowed(doc broker.DocID, origin string, kind platform.DeviceKind, epoch uint64) bool {
	if top, ok := t.topSite(); !ok || top.ID != doc || top.Origin != origin {
		return false
	}
	stored := uint8(proto.DecisionAsk)
	if t.o.CaptureDecision != nil {
		cam, mic := t.o.CaptureDecision(origin)
		stored = cam
		if kind == platform.AudioInput {
			stored = mic
		}
		if stored == proto.DecisionBlock {
			return false
		}
	}
	t.capt.mu.Lock()
	defer t.capt.mu.Unlock()
	if t.capt.mediaEpoch != epoch {
		return false
	}
	if t.o.CaptureDecision != nil && stored == proto.DecisionAllow {
		return true
	}
	g := t.capt.grant
	if g.doc != doc {
		return false
	}
	if kind == platform.AudioInput {
		return g.microphone
	}
	return g.camera
}

// captureDevices answers KCaptureDevices: the system's devices under the
// tab's handles; labels only of kinds the site may use (before that, a
// page sees no labels either).
func (t *Tab) captureDevices(m wire.Msg, r wire.Responder) {
	if m.ID == 0 || len(m.Payload) != 0 {
		t.fail(errors.New("host: bad device list request"))
		return
	}
	if t.o.Capture == nil {
		r.Reply(proto.KCaptureDevices, proto.EncodeDevices(nil))
		return
	}
	go func() {
		ds, err := t.o.Capture.Devices()
		if err != nil {
			ds = nil
		}
		top, ok := t.topSite()
		labels := map[platform.DeviceKind]bool{}
		out := make([]platform.DeviceInfo, 0, len(ds))
		t.watchDevices()
		if ok {
			for _, k := range []platform.DeviceKind{platform.VideoInput, platform.AudioInput} {
				labels[k] = t.mayList(top, k)
			}
		}
		t.capt.mu.Lock()
		for _, d := range ds {
			if d.Kind != platform.VideoInput && d.Kind != platform.AudioInput || len(out) >= proto.MaxCaptureDevices {
				continue
			}
			h := t.capt.handleOf(d.ID)
			if h == "" {
				continue
			}
			o := d
			o.ID, o.GroupID = h, ""
			if !labels[d.Kind] {
				o.Label = ""
			} else {
				o.GroupID = t.capt.groupOf(d.GroupID)
			}
			out = append(out, o)
		}
		t.capt.mu.Unlock()
		r.Reply(proto.KCaptureDevices, proto.EncodeDevices(out))
	}()
}

// watchDevices starts telling the tab of device changes (its page
// listens for devicechange, or listed the devices).
func (t *Tab) watchDevices() {
	if t.o.Capture == nil {
		return
	}
	t.capt.mu.Lock()
	defer t.capt.mu.Unlock()
	if t.capt.watching {
		return
	}
	t.capt.watching = true
	cancel := t.o.Capture.WatchDevices(func() { t.mux.Notify(proto.KCaptureDevicesChanged, nil) })
	go func() { <-t.proc.Done(); cancel() }()
}

// mayList: the site may use some device of kind (labels are shown).
func (t *Tab) mayList(top broker.Doc, kind platform.DeviceKind) bool {
	if t.o.CaptureDecision != nil {
		cam, mic := t.o.CaptureDecision(top.Origin)
		if kind == platform.VideoInput && cam == proto.DecisionAllow || kind == platform.AudioInput && mic == proto.DecisionAllow {
			return true
		}
	}
	t.capt.mu.Lock()
	defer t.capt.mu.Unlock()
	g := t.capt.grant
	return g.doc == top.ID && (kind == platform.VideoInput && g.camera || kind == platform.AudioInput && g.microphone)
}

// capturePrompt answers a KCapturePrompt: the browser prompts for the
// committed top-level origin, from its own device list. Camera and
// microphone prompts need no input, unless this document refused one
// (as for location); screen sharing needs a click or key press in the
// document within activationWindow.
func (t *Tab) capturePrompt(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeCaptureRequest(m.Payload)
	if err == nil && m.ID == 0 {
		err = errors.New("host: capture prompt without a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	refuse := func() { r.Reply(proto.KCapturePrompt, proto.CaptureDecision{Dismissed: true}.Encode()) }
	top, gen0, ok := t.currentSite()
	if !ok || q.Origin != top.Origin || t.o.OnCapturePrompt == nil || t.o.Capture == nil || t.hidden.Load() {
		refuse()
		return
	}
	last := t.lastActivation()
	fresh := !last.IsZero() && time.Since(last) <= activationWindow
	t.capt.mu.Lock()
	needInput := q.Display || q.Camera && t.capt.asked[platform.VideoInput] == top.ID || q.Microphone && t.capt.asked[platform.AudioInput] == top.ID
	t.capt.mu.Unlock()
	t.perm.mu.Lock()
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
	go func() {
		idle := sync.OnceFunc(func() { // before the reply, as in permRequest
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
		p := CapturePrompt{Origin: top.Origin, Camera: q.Camera, Microphone: q.Microphone, Display: q.Display,
			DisplayAudio: q.DisplayAudio, MonitorAllowed: q.MonitorAllowed, SelfAllowed: q.SelfAllowed, CanRemember: !q.Display}
		offered := map[string]bool{}
		if q.Camera || q.Microphone {
			ds, _ := t.o.Capture.Devices()
			want := func(l []string) map[string]bool {
				m := map[string]bool{}
				for _, h := range l {
					m[h] = true
				}
				return m
			}
			cams, mics := want(q.Cameras), want(q.Microphones)
			t.capt.mu.Lock()
			for _, d := range ds {
				h := t.capt.handleOf(d.ID)
				if h == "" {
					continue
				}
				o := d
				o.ID = h
				switch {
				case d.Kind == platform.VideoInput && q.Camera && (len(cams) == 0 || cams[h]):
					p.Cameras = append(p.Cameras, o)
					offered[h] = true
				case d.Kind == platform.AudioInput && q.Microphone && (len(mics) == 0 || mics[h]):
					p.Microphones = append(p.Microphones, o)
					offered[h] = true
				}
			}
			t.capt.mu.Unlock()
			if q.Camera && len(p.Cameras) == 0 || q.Microphone && len(p.Microphones) == 0 {
				idle()
				r.Error(proto.CaptureNotFound)
				return
			}
		}
		c := t.o.OnCapturePrompt(p, cancel)
		canceled := false
		select {
		case <-cancel:
			c, canceled = CaptureChoice{Dismissed: true}, true
		default:
		}
		now, ok := t.topSite()
		t.perm.mu.Lock()
		current := t.perm.gen == gen && ok && now.ID == top.ID
		t.perm.mu.Unlock()
		if !current {
			c = CaptureChoice{Dismissed: true}
		}
		res := proto.CaptureDecision{Allow: c.Allow, Dismissed: c.Dismissed}
		t.capt.mu.Lock()
		if current {
			g := &t.capt.grant
			if g.doc != top.ID {
				*g = captureGrant{doc: top.ID}
			}
			if !c.Allow && !canceled && !c.Dismissed && !q.Display {
				t.noteBlockedLocked(top.ID, q.Camera, q.Microphone)
			}
			if !c.Allow && !canceled {
				if t.capt.asked == nil {
					t.capt.asked = map[platform.DeviceKind]broker.DocID{}
				}
				if q.Camera {
					t.capt.asked[platform.VideoInput] = top.ID
				}
				if q.Microphone {
					t.capt.asked[platform.AudioInput] = top.ID
				}
			}
			if c.Allow {
				// Only a choice the browser offered.
				ok := (!q.Camera || offered[c.Camera]) && (!q.Microphone || offered[c.Microphone]) && (!c.DisplayTab || q.SelfAllowed)
				switch {
				case !ok:
					res = proto.CaptureDecision{}
				default:
					// A remembered allow is the profile's (a later change
					// in Settings applies at once); else for the visit.
					visit := !c.Remember || t.o.CaptureDecision == nil
					if q.Camera {
						g.camera, res.Camera = g.camera || visit, c.Camera
					}
					if q.Microphone {
						g.microphone, res.Microphone = g.microphone || visit, c.Microphone
					}
					if q.Display {
						// The audio is the tab's own ("share tab audio"):
						// the browser opens no system audio for a screen.
						res.Display, res.DisplayTab = true, c.DisplayTab
						res.DisplayAudio = c.DisplayTab && c.DisplayAudio && q.DisplayAudio
						if !c.DisplayTab {
							g.display = &displayGrant{id: c.DisplayID, kind: c.DisplayKind, picker: c.DisplayPicker}
						}
					}
				}
			}
		}
		t.capt.mu.Unlock()
		t.captureChanged(top.Origin) // the blocked state
		idle()
		r.Reply(proto.KCapturePrompt, res.Encode())
	}()
}

// paced sends a stream's records one at a time, each write on its own
// goroutine: a tab that withholds credit cannot hold the device's
// goroutine, and is ended if a write stays stuck.
type paced struct {
	t       *Tab
	s       wire.StreamWriter
	mu      sync.Mutex
	pending bool
	done    chan struct{} // closed when the pending write returns
	failed  bool
}

// try starts writing b unless a write is pending (false: dropped).
func (p *paced) try(b ...[]byte) bool {
	p.mu.Lock()
	if p.pending || p.failed {
		p.mu.Unlock()
		return false
	}
	p.pending = true
	done := make(chan struct{})
	p.done = done
	p.mu.Unlock()
	timer := time.AfterFunc(captureWriteTimeout, func() {
		p.t.fail(errors.New("host: tab stopped reading a capture stream"))
	})
	go func() {
		defer close(done)
		var err error
		for _, x := range b {
			if _, err = p.s.Write(x); err != nil {
				break
			}
		}
		timer.Stop()
		p.mu.Lock()
		p.pending = false
		if err != nil {
			p.failed = true
		}
		p.mu.Unlock()
	}()
	return true
}

// finish waits for a pending write, then ends the stream with err; no
// write starts after it (a frame would split from its head).
func (p *paced) finish(err error) {
	p.mu.Lock()
	p.failed = true
	done := p.done
	p.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-p.t.proc.Done():
			return
		}
	}
	p.s.Close(err)
}

func captureErr(err error) error {
	switch {
	case errors.Is(err, platform.ErrCaptureDenied):
		return errors.New(proto.CaptureDenied)
	case errors.Is(err, platform.ErrDeviceNotFound), errors.Is(err, platform.ErrNoCapture):
		return errors.New(proto.CaptureNotFound)
	case errors.Is(err, platform.ErrDeviceBusy):
		return errors.New(proto.CaptureBusy)
	case errors.Is(err, platform.ErrDeviceLost):
		return errors.New(proto.CaptureLost)
	}
	return errors.New(proto.CaptureClosed)
}

// addSession registers an open device of the committed document; false
// if the document changed, there are too many, or it is not allowed any
// more (checked after registering: a Stop or a revocation running
// meanwhile either sees the session or is seen here).
func (t *Tab) addSession(s *session, allowed func() bool) bool {
	top, ok := t.topSite()
	t.capt.mu.Lock()
	if !ok || top.ID != s.doc || len(t.capt.sessions) >= maxCaptureSessions {
		t.capt.mu.Unlock()
		return false
	}
	if t.capt.sessions == nil {
		t.capt.sessions = map[*session]bool{}
	}
	t.capt.sessions[s] = true
	t.capt.mu.Unlock()
	if !allowed() {
		t.capt.mu.Lock()
		delete(t.capt.sessions, s)
		t.capt.mu.Unlock()
		return false
	}
	t.captureChanged(top.Origin)
	return true
}

func (t *Tab) removeSession(s *session, origin string) {
	t.capt.mu.Lock()
	_, ok := t.capt.sessions[s]
	delete(t.capt.sessions, s)
	t.capt.mu.Unlock()
	if ok {
		t.captureChanged(origin)
	}
}

// captureChanged reports the open devices to the indicators.
func (t *Tab) captureChanged(origin string) {
	t.capt.mu.Lock()
	var l CaptureLive
	for s := range t.capt.sessions {
		switch {
		case s.kind == platform.VideoInput:
			l.Camera = true
		case s.kind == platform.AudioInput:
			l.Microphone = true
		case s.kind == 0:
			l.Screen = true
			l.Surface = "monitor"
			if s.disp == platform.DisplayWindow {
				l.Surface = "window"
			}
		}
	}
	if top, ok := t.topSite(); ok && t.capt.blockedDoc == top.ID {
		l.CameraBlocked, l.MicrophoneBlocked = t.capt.blockedCam, t.capt.blockedMic
	}
	if top, ok := t.topSite(); ok && t.capt.selfDoc == top.ID && !l.Screen {
		l.Screen, l.Surface = true, "browser"
	}
	if l.Camera || l.Microphone || l.Screen || l.CameraBlocked || l.MicrophoneBlocked {
		l.Origin = origin
	}
	changed := l != t.capt.live
	t.capt.live = l
	t.capt.mu.Unlock()
	if changed && t.o.OnCaptureState != nil {
		t.o.OnCaptureState(l)
	}
}

// StopCapture closes the tab's open devices: media (camera and
// microphone), display (screens), or both; the page sees its tracks
// end, and devices still opening are refused. As in one process the
// document keeps its camera and microphone grants for its visit (the
// indicators show it if it opens them again); a screen not opened yet
// is not shared.
func (t *Tab) StopCapture(media, display bool) {
	t.capt.mu.Lock()
	var closing []*session
	for s := range t.capt.sessions {
		if media && s.kind != 0 || display && s.kind == 0 {
			closing = append(closing, s)
		}
	}
	if media {
		t.capt.mediaEpoch++
	}
	self := display && t.capt.selfDoc != 0
	if display {
		t.capt.displayEpoch++
		t.capt.grant.display = nil
		t.capt.selfDoc = 0
	}
	t.capt.mu.Unlock()
	if self {
		t.mux.Notify(proto.KStopSelfCapture, nil)
		if top, ok := t.topSite(); ok {
			t.captureChanged(top.Origin)
		}
	}
	t.perm.mu.Lock()
	t.permChangedLocked() // sessions check again
	t.perm.mu.Unlock()
	for _, s := range closing {
		s.close()
	}
}

// captureCommitted: a new top-level document; the old one's devices
// close (as in one process) and its grants end.
func (t *Tab) captureCommitted() {
	var cam, mic uint8
	top, ok := t.topSite()
	if ok && t.o.CaptureDecision != nil {
		cam, mic = t.o.CaptureDecision(top.Origin)
	}
	t.capt.mu.Lock()
	t.capt.grant = captureGrant{}
	t.capt.mediaEpoch++
	t.capt.displayEpoch++
	t.capt.seenDoc, t.capt.seenCam, t.capt.seenMic = top.ID, cam, mic
	t.capt.blockedDoc, t.capt.blockedCam, t.capt.blockedMic = 0, false, false
	t.capt.selfDoc = 0
	var closing []*session
	for s := range t.capt.sessions {
		closing = append(closing, s)
	}
	t.capt.mu.Unlock()
	for _, s := range closing {
		go s.close()
	}
}

// captureRefresh: the stored decisions changed (under stateMu). A
// change of a kind away from allow ends the document's grant of that
// kind (its sessions then close), as in one process.
func (t *Tab) captureRefresh() {
	top, ok := t.topSite()
	if !ok || t.o.CaptureDecision == nil {
		return
	}
	cam, mic := t.o.CaptureDecision(top.Origin)
	t.capt.mu.Lock()
	defer t.captureChanged(top.Origin) // after the unlock below: the blocked state
	defer t.capt.mu.Unlock()
	if t.capt.seenDoc == top.ID && t.capt.blockedDoc == top.ID {
		// A block lifted (or changed) for that kind: no longer shown.
		if cam != t.capt.seenCam && cam != proto.DecisionBlock {
			t.capt.blockedCam = false
		}
		if mic != t.capt.seenMic && mic != proto.DecisionBlock {
			t.capt.blockedMic = false
		}
	}
	if t.capt.seenDoc == top.ID && t.capt.grant.doc == top.ID {
		if cam != t.capt.seenCam && cam != proto.DecisionAllow {
			t.capt.grant.camera = false
		}
		if mic != t.capt.seenMic && mic != proto.DecisionAllow {
			t.capt.grant.microphone = false
		}
	}
	t.capt.seenDoc, t.capt.seenCam, t.capt.seenMic = top.ID, cam, mic
}

// noteBlockedLocked records a refusal by a block for doc (capt.mu held).
func (t *Tab) noteBlockedLocked(doc broker.DocID, cam, mic bool) {
	if t.capt.blockedDoc != doc {
		t.capt.blockedDoc, t.capt.blockedCam, t.capt.blockedMic = doc, false, false
	}
	t.capt.blockedCam = t.capt.blockedCam || cam
	t.capt.blockedMic = t.capt.blockedMic || mic
}

// captureSelf handles a KCaptureSelf: the page captures this tab (or
// stopped). Only for the indicators: a tab claiming it does shows more.
func (t *Tab) captureSelf(m wire.Msg) {
	if m.ID != 0 || len(m.Payload) != 1 || m.Payload[0] > 1 {
		t.fail(errors.New("host: bad self capture report"))
		return
	}
	top, ok := t.topSite()
	if !ok {
		return
	}
	t.capt.mu.Lock()
	if m.Payload[0] == 1 {
		t.capt.selfDoc = top.ID
	} else {
		t.capt.selfDoc = 0
	}
	t.capt.mu.Unlock()
	t.captureChanged(top.Origin)
}

// captureBlocked handles a KCaptureBlocked: the tab's engine refused a
// request by the stored block it was told of; shown only for kinds the
// profile does block for the committed site.
func (t *Tab) captureBlocked(m wire.Msg) {
	if m.ID != 0 || len(m.Payload) != 2 || m.Payload[0] > 1 || m.Payload[1] > 1 {
		t.fail(errors.New("host: bad capture block report"))
		return
	}
	top, ok := t.topSite()
	if !ok || t.o.CaptureDecision == nil {
		return
	}
	cam, mic := t.o.CaptureDecision(top.Origin)
	c := m.Payload[0] == 1 && cam == proto.DecisionBlock
	mc := m.Payload[1] == 1 && mic == proto.DecisionBlock
	if !c && !mc {
		return
	}
	t.capt.mu.Lock()
	t.noteBlockedLocked(top.ID, c, mc)
	t.capt.mu.Unlock()
	t.captureChanged(top.Origin)
}

// watchSession closes s when its document may no longer use it: a new
// document or a decision changed (Settings).
func (t *Tab) watchSession(s *session, allowed func() bool, stop <-chan struct{}) {
	for {
		// Subscribe, then check: no change is missed.
		ch := t.permChanges()
		if !allowed() {
			s.close()
			return
		}
		select {
		case <-ch:
		case <-stop:
			return
		case <-t.proc.Done():
			return
		}
	}
}

// openVideo streams a camera or screen capture to the tab.
func (t *Tab) openVideo(s wire.StreamWriter, r wire.Responder, top broker.Doc, sess *session, open func() (platform.VideoCapture, error), allowed func() bool) {
	defer func() { <-t.capt.streams }()
	type result struct {
		vc  platform.VideoCapture
		err error
	}
	opened := make(chan result, 1)
	go func() {
		vc, err := open()
		opened <- result{vc, err}
	}()
	var res result
	select {
	case res = <-opened:
	case <-time.After(captureOpenTimeout):
		go func() {
			if r := <-opened; r.vc != nil {
				r.vc.Close()
			}
		}()
		s.Close(errors.New(proto.CaptureClosed))
		return
	case <-r.Canceled():
		go func() {
			if r := <-opened; r.vc != nil {
				r.vc.Close()
			}
		}()
		s.Close(nil)
		return
	}
	if res.err != nil {
		s.Close(captureErr(res.err))
		return
	}
	vc := res.vc
	var once sync.Once
	stop := make(chan struct{})
	sess.close = func() { once.Do(func() { close(stop); vc.Close() }) }
	if !t.addSession(sess, allowed) {
		sess.close()
		s.Close(errors.New(proto.CaptureDenied))
		return
	}
	defer t.removeSession(sess, top.Origin)
	defer sess.close()
	go t.watchSession(sess, allowed, stop)
	p := &paced{t: t, s: s}
	p.try(proto.EncodeFormat(vc.Format())) // the first write: never dropped; bounded as the rest
	err := vc.Start(func(f *platform.RawFrame) {
		select {
		case <-stop:
			return
		default:
		}
		if f.Validate() != nil {
			return
		}
		h := proto.FrameHead{Width: f.Format.Width, Height: f.Format.Height, Pix: int(f.Format.Pix), FPS: f.Format.FPS,
			Rotation: f.Rotation, Captured: f.Captured}
		var planes [][]byte
		total := 0
		n := f.Format.Pix.Planes()
		for i := range n {
			h.Strides[i], h.Lens[i] = f.Strides[i], len(f.Planes[i])
			total += len(f.Planes[i])
		}
		if total > proto.MaxFrameBytes {
			return
		}
		h.Planes = uint16(n)
		buf := make([]byte, 0, total) // the backend reuses its buffers
		for i := range n {
			buf = append(buf, f.Planes[i]...)
		}
		planes = append(planes, h.Encode(), buf)
		p.try(planes...) // dropped if the tab is behind
	})
	if err != nil {
		p.finish(captureErr(err))
		return
	}
	select {
	case <-vc.Done():
		if e := vc.Err(); e != nil {
			p.finish(captureErr(e))
			return
		}
		p.finish(errors.New(proto.CaptureClosed))
	case <-stop:
		p.finish(errors.New(proto.CaptureClosed))
	case <-r.Canceled():
		p.finish(nil)
	case <-t.proc.Done():
	}
}

// cameraOpen answers a KCameraOpen.
func (t *Tab) cameraOpen(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeCameraOpen(m.Payload)
	if err == nil && m.ID == 0 {
		err = errors.New("host: camera without a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	top, ok := t.topSite()
	t.capt.mu.Lock()
	epoch := t.capt.mediaEpoch
	t.capt.mu.Unlock()
	if !ok || t.o.Capture == nil || !t.mediaAllowed(top.ID, top.Origin, platform.VideoInput, epoch) {
		r.Error(proto.CaptureDenied)
		return
	}
	t.capt.mu.Lock()
	id, known := t.capt.handles[q.Handle]
	t.capt.mu.Unlock()
	if !known {
		r.Error(proto.CaptureNotFound)
		return
	}
	s, ok := t.captureStream(r)
	if !ok {
		return
	}
	allowed := func() bool { return t.mediaAllowed(top.ID, top.Origin, platform.VideoInput, epoch) }
	go t.openVideo(s, r, top, &session{kind: platform.VideoInput, doc: top.ID}, func() (platform.VideoCapture, error) {
		if err := t.o.Capture.RequestOSCapturePermission(platform.VideoInput); err != nil {
			return nil, platform.ErrCaptureDenied
		}
		return t.o.Capture.OpenCamera(id, q.Want)
	}, allowed)
}

// captureStream takes a stream slot for a capture.
func (t *Tab) captureStream(r wire.Responder) (wire.StreamWriter, bool) {
	select {
	case t.capt.streams <- struct{}{}:
	default:
		r.Error(proto.CaptureBusy)
		return nil, false
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		<-t.capt.streams
		r.Error(proto.CaptureBusy)
		return nil, false
	}
	return s, true
}

// displayOpen answers a KDisplayOpen: the source the user chose in this
// document's last prompt, opened once.
func (t *Tab) displayOpen(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeDisplayOpen(m.Payload)
	if err == nil && m.ID == 0 {
		err = errors.New("host: display without a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	top, ok := t.topSite()
	t.capt.mu.Lock()
	g, epoch := t.capt.grant.display, t.capt.displayEpoch
	if !ok || t.capt.grant.doc != top.ID || g == nil {
		t.capt.mu.Unlock()
		r.Error(proto.CaptureDenied)
		return
	}
	t.capt.grant.display = nil // one capture per prompt
	t.capt.mu.Unlock()
	if t.o.Capture == nil {
		r.Error(proto.CaptureNotFound)
		return
	}
	s, ok := t.captureStream(r)
	if !ok {
		return
	}
	allowed := func() bool {
		now, ok := t.topSite()
		t.capt.mu.Lock()
		defer t.capt.mu.Unlock()
		return ok && now.ID == top.ID && t.capt.displayEpoch == epoch
	}
	go t.openVideo(s, r, top, &session{doc: top.ID, disp: g.kind}, func() (platform.VideoCapture, error) {
		sc, err := t.o.Capture.ScreenCapture(nil)
		if err != nil {
			return nil, err
		}
		if g.picker && g.kind == platform.DisplayWindow {
			if wp, ok := sc.(platform.WindowPicker); ok {
				return wp.OpenWindow(q.FPS, q.Cursor)
			}
		}
		return sc.Open(g.id, q.FPS, q.Cursor)
	}, allowed)
}

// audioOpen answers a KAudioOpen.
func (t *Tab) audioOpen(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeAudioOpen(m.Payload)
	if err == nil && m.ID == 0 {
		err = errors.New("host: audio without a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	top, ok := t.topSite()
	// The system's audio (Loopback) is never shared: as in one process,
	// a shared screen has no audio (a shared tab's is the tab's own).
	if !ok || t.o.Capture == nil || q.Loopback {
		r.Error(proto.CaptureDenied)
		return
	}
	t.capt.mu.Lock()
	epoch := t.capt.mediaEpoch
	id, known := t.capt.handles[q.Handle]
	t.capt.mu.Unlock()
	if !t.mediaAllowed(top.ID, top.Origin, platform.AudioInput, epoch) {
		r.Error(proto.CaptureDenied)
		return
	}
	if !known {
		r.Error(proto.CaptureNotFound)
		return
	}
	allowed := func() bool { return t.mediaAllowed(top.ID, top.Origin, platform.AudioInput, epoch) }
	s, ok := t.captureStream(r)
	if !ok {
		return
	}
	go t.openAudio(s, r, top, q, id, allowed)
}

func (t *Tab) openAudio(s wire.StreamWriter, r wire.Responder, top broker.Doc, q proto.AudioOpen, id string, allowed func() bool) {
	defer func() { <-t.capt.streams }()
	type result struct {
		ac  platform.AudioCapture
		err error
	}
	opened := make(chan result, 1)
	go func() {
		if err := t.o.Capture.RequestOSCapturePermission(platform.AudioInput); err != nil {
			opened <- result{nil, platform.ErrCaptureDenied}
			return
		}
		ac, err := t.o.Capture.OpenAudioInput(platform.AudioCaptureConfig{DeviceID: id, SampleRate: q.SampleRate,
			Channels: q.Channels, Frames: q.Frame, Voice: q.Voice})
		opened <- result{ac, err}
	}()
	var res result
	select {
	case res = <-opened:
	case <-time.After(captureOpenTimeout):
		go func() {
			if r := <-opened; r.ac != nil {
				r.ac.Close()
			}
		}()
		s.Close(errors.New(proto.CaptureClosed))
		return
	case <-r.Canceled():
		go func() {
			if r := <-opened; r.ac != nil {
				r.ac.Close()
			}
		}()
		s.Close(nil)
		return
	}
	if res.err != nil {
		s.Close(captureErr(res.err))
		return
	}
	ac := res.ac
	c := ac.Config()
	frames := c.Frames
	if frames <= 0 || frames*c.Channels > proto.MaxAudioChunk {
		frames = max(1, proto.MaxAudioChunk/max(1, c.Channels))
	}
	var once sync.Once
	stop := make(chan struct{})
	sess := &session{kind: platform.AudioInput, doc: top.ID}
	sess.close = func() { once.Do(func() { close(stop); ac.Close() }) }
	if !t.addSession(sess, allowed) {
		sess.close()
		s.Close(errors.New(proto.CaptureDenied))
		return
	}
	defer t.removeSession(sess, top.Origin)
	defer sess.close()
	go t.watchSession(sess, allowed, stop)
	pf := ac.Processing()
	head := proto.AudioHead{SampleRate: c.SampleRate, Channels: c.Channels, Frames: frames, EchoCancelled: pf.EchoCancelled,
		NoiseSuppressed: pf.NoiseSuppressed, GainControlled: pf.GainControlled, Latency: ac.Latency()}
	go func() {
		select {
		case <-r.Canceled():
			sess.close()
		case <-t.proc.Done():
			sess.close()
		case <-stop:
		}
	}()
	p := &paced{t: t, s: s}
	p.try(head.Encode()) // the first write: never dropped; bounded as the rest
	buf := make([]float32, frames*c.Channels)
	for {
		if _, err := ac.Read(buf); err != nil {
			select {
			case <-stop:
				p.finish(errors.New(proto.CaptureClosed))
			default:
				p.finish(captureErr(err))
			}
			return
		}
		pos, at := ac.Position()
		b := make([]byte, proto.AudioChunkHeadSize+4*len(buf))
		putU64(b, uint64(pos))
		putU64(b[8:], uint64(at.UnixNano()))
		for i, v := range buf {
			putF32(b[proto.AudioChunkHeadSize+4*i:], v)
		}
		p.try(b) // dropped if the tab is behind (it reads late audio as silence)
	}
}

func putU64(b []byte, v uint64) { binary.LittleEndian.PutUint64(b, v) }

func putF32(b []byte, v float32) { binary.LittleEndian.PutUint32(b, math.Float32bits(v)) }
