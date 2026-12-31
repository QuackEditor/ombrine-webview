package host

import (
	"browser/contentblock"
	"browser/engine"
	"browser/profile"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"image"
	"strings"
	"time"
)

func (t *Tab) privacyRules(m wire.Msg, r wire.Responder) {
	var q proto.PrivacyQuery
	if m.ID == 0 || proto.DecodePrivacy(m.Payload, &q) != nil || len(q.URL) > 16384 || len(q.ParentURL) > 16384 {
		r.Error("invalid privacy query")
		return
	}
	// A budget of matches (mux worker only): a page creates a document
	// per frame, not hundreds a second.
	now := time.Now()
	t.rulesTokens = min(privacyBurst, t.rulesTokens+now.Sub(t.rulesAt).Seconds()*privacyRate)
	t.rulesAt = now
	if t.rulesTokens < 1 {
		r.Error("privacy rate")
		return
	}
	t.rulesTokens--
	if !t.privacyBusy.CompareAndSwap(false, true) {
		r.Error("privacy busy")
		return
	}
	// Matching lists must never occupy the single mux worker.
	stream := r.Stream()
	if wire.StreamErr(stream) != nil {
		t.privacyBusy.Store(false)
		return
	}
	go func() {
		defer t.privacyBusy.Store(false)
		v, err := t.net.RulesFor(q.URL, q.ParentURL)
		if err != nil {
			stream.Close(broker.ErrDenied)
			return
		}
		var prefs *profile.PrefStore
		if t.o.Profile != nil {
			prefs = t.o.Profile.Prefs()
		}
		fix := engine.ReadJSOffPrefs(prefs)
		v.Fixups = &contentblock.JSFixups{LazyImages: fix.LazyImages, EmptyShell: fix.EmptyShell}
		b := proto.EncodePrivacy(v)
		if b == nil {
			stream.Close(proto.ErrBad)
			return
		}
		_, err = stream.Write(b)
		stream.Close(err)
	}()
}

const (
	privacyRate  = 100 // matches a second, sustained
	privacyBurst = 400
)

// reloadNotice passes on a tab's reload notice (mux worker): a repeat of
// the last one only after a second, at most four a second in all, since
// each costs a browser user-queue task.
func (t *Tab) reloadNotice(n engine.ReloadNotice) {
	now := time.Now()
	if n == t.reloadLast && now.Sub(t.reloadAt) < time.Second || now.Sub(t.reloadAt) < 250*time.Millisecond {
		return
	}
	t.reloadLast, t.reloadAt = n, now
	t.o.OnReloadNotice(n)
}

func (t *Tab) ContentBlocking() (int, bool, bool, uint64) { return t.net.ContentBlocking() }

// JavaScriptState returns a cached, bounded renderer observation. The broker
// remains the authority for the effective tier and all request admission.
func (t *Tab) JavaScriptState() proto.PrivacyState {
	t.privacyMu.Lock()
	v := t.privacyValue
	if time.Since(t.privacyAt) > 250*time.Millisecond {
		t.privacyAt = time.Now()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			m, err := t.mux.Call(ctx, proto.KPrivacyState, nil)
			var st proto.PrivacyState
			if err != nil || proto.DecodePrivacy(m.Payload, &st) != nil || len(st.URL) > 16384 || st.Scripts < 0 || st.Scripts > 1<<30 || st.Tier > 2 {
				return
			}
			top, ok := t.net.Docs.Top()
			if !ok || top.URL.String() != st.URL {
				return
			}
			st.Tier = uint8(top.JSTier)
			t.privacyMu.Lock()
			changed := t.privacyValue != st
			t.privacyValue = st
			t.privacyMu.Unlock()
			if changed && t.o.OnPrivacyState != nil {
				t.o.OnPrivacyState(st)
			}
		}()
	}
	t.privacyMu.Unlock()
	if top, ok := t.net.Docs.Top(); !ok || top.URL.String() != v.URL {
		return proto.PrivacyState{}
	}
	return v
}

// Pick is reachable only from the browser's own picker. No child message can
// write filters or settings; the UI validates and saves the user's chosen text.
type pickRequest struct {
	q    proto.Pick
	done func(engine.PickInfo, bool)
}

func (t *Tab) Pick(q proto.Pick, done func(engine.PickInfo, bool)) {
	select {
	case t.pickRequests <- pickRequest{q, done}:
	default:
		if done != nil {
			go done(engine.PickInfo{}, false)
		}
	}
}
func (t *Tab) pickWorker() {
	for {
		select {
		case <-t.proc.Done():
			return
		case req := <-t.pickRequests:
			t.runPick(req.q, req.done)
		}
	}
}
func (t *Tab) runPick(q proto.Pick, done func(engine.PickInfo, bool)) {

	var out struct {
		Info engine.PickInfo
		OK   bool
	}
	if len(q.Filter) <= 8192 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		m, err := t.mux.Call(ctx, proto.KPick, proto.EncodePrivacy(q))
		if err == nil && len(m.Payload) <= 128<<10 {
			if proto.DecodePrivacy(m.Payload, &out) != nil {
				out.Info = engine.PickInfo{}
				out.OK = false
			}
		}
	}
	if len(out.Info.Label) > 4096 || len(out.Info.Filters) > 32 || len(out.Info.Matches) > 256 || len(out.Info.Unlock) > 8 {
		out.Info = engine.PickInfo{}
	}
	valid := func(r image.Rectangle) bool {
		return r.Min.X >= -1<<20 && r.Min.Y >= -1<<20 && r.Max.X <= 1<<20 && r.Max.Y <= 1<<20 && r.Max.X >= r.Min.X && r.Max.Y >= r.Min.Y
	}
	if !valid(out.Info.Rect) || out.Info.Count < 0 || out.Info.Count > 1000000 {
		out.Info = engine.PickInfo{}
		out.OK = false
	}
	for _, r := range out.Info.Matches {
		if !valid(r) {
			out.Info = engine.PickInfo{}
			out.OK = false
			break
		}
	}
	for _, f := range out.Info.Filters {
		if !t.validPickedRule(f, false) {
			out.Info = engine.PickInfo{}
			out.OK = false
			break
		}
	}
	for _, f := range out.Info.Unlock {
		if !t.validPickedRule(f, true) {
			out.Info = engine.PickInfo{}
			out.OK = false
			break
		}
	}

	if done != nil {
		done(out.Info, out.OK)
	}
}

// A compromised renderer may propose only site-scoped cosmetic rules for one
// of its actual documents. Scroll unlock proposals have fixed declarations.
func (t *Tab) validPickedRule(rule string, unlock bool) bool {
	if len(rule) > 8192 || strings.ContainsAny(rule, "\r\n") {
		return false
	}
	var host string
	if unlock {
		var rest string
		host, rest, _ = strings.Cut(rule, "##")
		if rest != "html:style(overflow: auto !important)" && rest != "body:style(overflow: auto !important)" {
			return false
		}
	} else {
		var ok bool
		host, _, ok = contentblock.CosmeticSelector(rule)
		if !ok {
			return false
		}
	}
	if host == "" {
		return false
	}
	_, ok := t.net.Docs.Find(func(d broker.Doc) bool { return d.URL != nil && contentblock.RuleHost(d.URL.Hostname()) == host })
	return ok
}
