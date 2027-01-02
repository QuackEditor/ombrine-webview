package host

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"browser/a11y"
	"browser/internal/geom"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

type axQuerier struct {
	t       *Tab
	session uint64
}

func (q axQuerier) CharRects(node a11y.NodeID, start, end int) []geom.Rect {
	res, ok := q.query(proto.AXText{Node: node, Op: "rects", Start: start, End: end})
	if !ok {
		return nil
	}
	return res.Rects
}

func (q axQuerier) OffsetAt(node a11y.NodeID, x, y float64) int {
	res, ok := q.query(proto.AXText{Node: node, Op: "offset", X: x, Y: y})
	if !ok {
		return -1
	}
	return res.Offset
}

func (q axQuerier) query(req proto.AXText) (proto.AXTextResult, bool) {
	targets := q.t.ax.targets.Load()
	if targets == nil || q.session != targets.session || targets.nodes[req.Node].ID == 0 {
		return proto.AXTextResult{}, false
	}
	req.Session, req.Epoch = targets.session, targets.epoch
	b := req.Encode()
	if b == nil {
		return proto.AXTextResult{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	m, err := q.t.mux.Call(ctx, proto.KAccessibilityText, b)
	if err != nil {
		return proto.AXTextResult{}, false
	}
	res, err := proto.DecodeAXTextResult(m.Payload)
	if err != nil {
		return proto.AXTextResult{}, false
	}
	if req.Op == "rects" && len(res.Rects) != req.End-req.Start && len(res.Rects) != 0 {
		return proto.AXTextResult{}, false
	}
	return res, true
}

type accessibilityState struct {
	inbox          atomic.Pointer[chan []byte]
	targets        atomic.Pointer[axTargets]
	mu             sync.Mutex
	mirror         *a11y.Mirror
	session, epoch uint64
	nodes          map[a11y.NodeID]a11y.Node
	root           a11y.NodeID
	queue          chan []byte
	last           time.Time
	stale          int // updates in a row for another session or while detached
}

// maxStaleAX bounds the ignored updates a tab may send: each is decoded
// in full first, and a well-behaved tab has at most a few in flight
// when its subscription changes.
const maxStaleAX = 8

// SetAccessibility binds only this tab's browser-owned mirror. A fresh
// subscription forces a full engine reset, including after process restart.
func (t *Tab) SetAccessibility(m *a11y.Mirror) {
	s := &t.ax
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mirror == m {
		return
	}
	if s.mirror != nil {
		s.mirror.SetHandler(nil, nil)
		s.mirror.Apply(&a11y.Update{Reset: true})
	}
	s.targets.Store(nil)
	s.session++
	s.stale = 0
	s.epoch = 0
	s.nodes = nil
	s.root = 0
	s.last = time.Time{}
	s.mirror = m
	if m != nil {
		m.SetBoundsClipping(true)
		m.SetHandler(axHandler{t, s.session}, axQuerier{t, s.session})
		if s.queue == nil {
			s.queue = make(chan []byte, 4)
			s.inbox.Store(&s.queue)
			go t.accessibilityLoop(s.queue)
		}
	}
	t.mux.Notify(proto.KAccessibility, (proto.AX{Session: s.session, Enabled: m != nil}).Encode())
}
func (t *Tab) stopAccessibility() {
	s := &t.ax
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mirror != nil {
		s.mirror.SetHandler(nil, nil)
		s.mirror.Apply(&a11y.Update{Reset: true})
	}
	s.targets.Store(nil)
	s.mirror = nil
	s.nodes = nil
	s.root = 0
}
func (t *Tab) accessibility(m wire.Msg) {
	s := &t.ax
	// Only bounded queueing happens on the mux's single worker.
	if m.ID != 0 || len(m.Payload) > proto.MaxAXMessage {
		t.fail(errors.New("host: invalid accessibility notification"))
		return
	}
	qp := s.inbox.Load()
	if qp == nil {
		return
	}
	q := *qp
	select {
	case q <- m.Payload:
	default:
		t.fail(errors.New("host: accessibility queue flooded"))
	}
}
func (t *Tab) accessibilityLoop(q <-chan []byte) {
	defer t.stopAccessibility()
	for {
		select {
		case <-t.mux.Done():
			return
		case b := <-q:
			s := &t.ax
			s.mu.Lock()
			allowed := s.allowUpdate(time.Now())
			s.mu.Unlock()
			if !allowed {
				t.fail(errors.New("host: accessibility update rate exceeded"))
				return
			}
			a, e := proto.DecodeAX(b)
			if e != nil {
				t.fail(e)
				return
			}
			s.mu.Lock()
			if a.Session != s.session || s.mirror == nil {
				s.stale++
				over := s.stale > maxStaleAX
				s.mu.Unlock()
				if over {
					t.fail(errors.New("host: accessibility updates for no subscription"))
					return
				}
				continue
			}
			s.stale = 0
			if a.Action != nil || (a.Update == nil && a.Enabled) {
				s.mu.Unlock()
				t.fail(errors.New("host: invalid accessibility update"))
				return
			}
			if a.Update == nil {
				// The tab ended its publication (an update its transport
				// could not carry): drop the subscription's tree, keep the
				// tab. A publication is one whatever Enabled says: the
				// flag belongs to the browser's subscription message,
				// and the tab never sets it on an update.
				s.mu.Unlock()
				t.stopAccessibility()
				continue
			}
			u, nodes, root, e := validateAX(a, s.nodes, s.root, s.epoch, t.viewport())
			if e == nil {
				if d, ok := t.net.Docs.Top(); ok && d.URL != nil {
					u.URL = d.URL.String()
				}
				s.nodes, s.root, s.epoch = nodes, root, a.Epoch
				s.targets.Store(&axTargets{session: s.session, epoch: s.epoch, nodes: nodes})
				s.mirror.Apply(u)
			}
			s.mu.Unlock()
			if e != nil {
				t.fail(e)
				return
			}
		}
	}
}

// A small burst tolerates IPC scheduling delays without letting a child
// sustain more than 34 publications per second.
func (s *accessibilityState) allowUpdate(now time.Time) bool {
	if s.last.After(now.Add(90 * time.Millisecond)) {
		return false
	}
	if s.last.Before(now) {
		s.last = now
	}
	s.last = s.last.Add(30 * time.Millisecond)
	return true
}

type axHandler struct {
	t       *Tab
	session uint64
}

// Published target snapshots are immutable. Platform actions never wait for
// validation or event subscribers, and never read a map being modified.
type axTargets struct {
	session, epoch uint64
	nodes          map[a11y.NodeID]a11y.Node
}

func (h axHandler) Do(a a11y.Action) bool {
	targets := h.t.ax.targets.Load()
	if targets == nil || h.session != targets.session || targets.nodes[a.Node].ID == 0 || a.Kind < a11y.DoDefault || a.Kind > a11y.DoReplaceText {
		return false
	}
	b := (proto.AX{Session: targets.session, Epoch: targets.epoch, Action: &a}).Encode()
	if b == nil || h.t.mux.Notify(proto.KAccessibilityAction, b) != nil {
		return false
	}
	if f := h.t.o.OnAccessibilityFocus; f != nil {
		switch a.Kind {
		case a11y.DoDefault, a11y.DoSelect, a11y.DoFocus, a11y.DoSetValue, a11y.DoReplaceText, a11y.DoSetSelection, a11y.DoSetCaret:
			f()
		}
	}
	return true
}

// Validate a transaction against the complete resulting tree before touching
// the Mirror. No child-selected tree IDs ever enter the platform hub.
func validateAX(a proto.AX, old map[a11y.NodeID]a11y.Node, root a11y.NodeID, epoch uint64, vp image.Rectangle) (*a11y.Update, map[a11y.NodeID]a11y.Node, a11y.NodeID, error) {
	bad := errors.New("host: malformed accessibility tree")
	u := a.Update
	if u == nil || a.Epoch == 0 || (!u.Reset && (epoch == 0 || a.Epoch != epoch)) || (u.Reset && a.Epoch <= epoch) {
		return nil, nil, 0, bad
	}
	nodes := make(map[a11y.NodeID]a11y.Node, len(old)+len(u.Nodes))
	if !u.Reset {
		for id, n := range old {
			nodes[id] = n
		}
	} else {
		root = 0
	}
	removed := map[a11y.NodeID]bool{}
	for _, id := range u.Removed {
		if old[id].ID == 0 || id <= 0 || removed[id] {
			return nil, nil, 0, bad
		}
		removed[id] = true
	}
	// Mirror removes descendants too. Traverse the old tree iteratively, so
	// overlapping removals are legal but unknown IDs are not.
	stack := append([]a11y.NodeID(nil), u.Removed...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n, ok := nodes[id]; ok {
			delete(nodes, id)
			stack = append(stack, n.Children...)
		}
	}
	seen := map[a11y.NodeID]bool{}
	for _, n := range u.Nodes {
		if n.ID <= 0 || n.Parent < 0 || n.ChildTree != 0 || seen[n.ID] || n.Role <= a11y.RoleUnknown || n.Role >= a11y.RoleWindow && n.Role != a11y.RoleSectionFooter || n.States&^((a11y.StateShowing<<1)-1) != 0 || n.Actions&^((a11y.ActShowMenu<<1)-1) != 0 || n.NameFrom > a11y.NameFromProhibited || n.Bounds.Min.X > n.Bounds.Max.X || n.Bounds.Min.Y > n.Bounds.Max.Y {
			return nil, nil, 0, bad
		}
		seen[n.ID] = true
		nodes[n.ID] = n
	}
	if len(nodes) > proto.MaxAXNodes {
		return nil, nil, 0, bad
	}
	if u.Root != 0 || u.Reset {
		root = u.Root
	}
	if len(nodes) == 0 {
		if root != 0 {
			return nil, nil, 0, bad
		}
	} else if nodes[root].ID == 0 || nodes[root].Parent != 0 || nodes[root].Role != a11y.RoleRootWebArea {
		return nil, nil, 0, bad
	}
	bytes := 0
	reached := map[a11y.NodeID]bool{}
	type step struct {
		id    a11y.NodeID
		depth int
	}
	todo := []step{}
	if root != 0 {
		todo = append(todo, step{root, 1})
	}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if reached[x.id] || x.depth > proto.MaxAXDepth {
			return nil, nil, 0, bad
		}
		reached[x.id] = true
		n := nodes[x.id]
		b, _ := json.Marshal(n)
		// Four times JSON length covers compact numeric ID arrays (8-byte
		// IDs can encode in two bytes); fixed overhead covers node/map headers.
		bytes += 4*len(b) + 1024
		if bytes > proto.MaxAXMemory {
			return nil, nil, 0, bad
		}
		for _, c := range n.Children {
			if c <= 0 || nodes[c].ID == 0 || nodes[c].Parent != n.ID {
				return nil, nil, 0, bad
			}
			todo = append(todo, step{c, x.depth + 1})
		}
		for _, ids := range [][]a11y.NodeID{n.LabelledBy, n.DescribedBy, n.Controls, n.FlowTo, n.Details, n.ErrorMessage, n.LabelFor, n.Owns} {
			for _, id := range ids {
				if nodes[id].ID == 0 {
					return nil, nil, 0, bad
				}
			}
		}
	}
	if len(reached) != len(nodes) || u.Focus != 0 && nodes[u.Focus].ID == 0 {
		return nil, nil, 0, bad
	}
	for _, p := range []a11y.Position{u.Caret, u.SelAnchor, u.SelFocus} {
		if p.Offset < 0 || p.Node != 0 && nodes[p.Node].ID == 0 {
			return nil, nil, 0, bad
		}
	}
	for _, e := range u.Events {
		if e.Index < -1 || e.Index > proto.MaxAXNodes || e.Offset < 0 || e.Offset > proto.MaxAXString || e.Child != 0 && nodes[e.Child].ID == 0 && old[e.Child].ID == 0 {
			return nil, nil, 0, bad
		}
		if e.Kind < a11y.EventFocus || e.Kind > a11y.EventScrolled || e.Node != 0 && nodes[e.Node].ID == 0 && !removed[e.Node] || e.State&^((a11y.StateShowing<<1)-1) != 0 {
			return nil, nil, 0, bad
		}
	}
	if u.Scale < 1.0/64 || u.Scale > 16 {
		return nil, nil, 0, bad
	}
	// Keep engine coordinates for actions and text offsets; clip each published
	// rectangle before any platform can map it into the browser window.
	out := *u
	out.Nodes = make([]a11y.Node, 0, len(nodes))
	clip := geom.Rect{Min: geom.Pt(u.ScrollX, u.ScrollY), Max: geom.Pt(u.ScrollX+float64(vp.Dx())/u.Scale, u.ScrollY+float64(vp.Dy())/u.Scale)}
	// Reclip all retained nodes on scroll/resize, while retaining incremental
	// transport. Their storage remains the original engine coordinate data.
	for _, n := range nodes {
		n.Bounds.Min.X = max(clip.Min.X, min(clip.Max.X, n.Bounds.Min.X))
		n.Bounds.Max.X = max(clip.Min.X, min(clip.Max.X, n.Bounds.Max.X))
		n.Bounds.Min.Y = max(clip.Min.Y, min(clip.Max.Y, n.Bounds.Min.Y))
		n.Bounds.Max.Y = max(clip.Min.Y, min(clip.Max.Y, n.Bounds.Max.Y))
		// Names, roles and states stay the page's, as in one process: the
		// tree sits under the browser's own web view node, which tells
		// assistive technology it is page content (browser-only roles and
		// grafts were refused above).
		out.Nodes = append(out.Nodes, n)
	}
	out.URL = "" // the browser's record, set by the caller
	out.ViewW = float64(vp.Dx()) / u.Scale
	out.ViewH = float64(vp.Dy()) / u.Scale
	out.Events = append([]a11y.Event(nil), u.Events...)
	return &out, nodes, root, nil
}
