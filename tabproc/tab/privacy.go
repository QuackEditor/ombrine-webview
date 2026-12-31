package tab

import (
	"browser/contentblock"
	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"io"
	"net/url"
	"time"
)

func (t *tab) documentRules(u, parent *url.URL) *contentblock.DocumentRules {
	rules := &contentblock.DocumentRules{}
	if u == nil {
		return rules
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	q := proto.PrivacyQuery{URL: u.String()}
	if parent != nil {
		q.ParentURL = parent.String()
	}
	_, stream, err := t.mux.CallStream(ctx, proto.KPrivacyRules, proto.EncodePrivacy(q))
	if err != nil || stream == nil {
		return &contentblock.DocumentRules{}
	}
	defer stream.Close()
	b, err := io.ReadAll(io.LimitReader(stream, proto.MaxPrivacyBytes+1))
	if err != nil || proto.DecodePrivacy(b, rules) != nil {
		return &contentblock.DocumentRules{}
	}
	return rules
}
func (t *tab) siteTier(u *url.URL) (profile.JSTier, bool) { return t.documentRules(u, nil).Tier, true }

func (t *tab) privacyCommand(m wire.Msg, r wire.Responder) {
	t.mu.Lock()
	p := t.page
	t.mu.Unlock()
	if p == nil || m.ID == 0 {
		r.Error("no page")
		return
	}
	if m.Kind == proto.KPrivacyState {
		if len(m.Payload) != 0 {
			r.Error("bad state query")
			return
		}
		t.mu.Lock()
		currentURL := t.state.URL
		t.mu.Unlock()
		tier, n, known := p.JavaScriptTier()
		r.Reply(m.Kind, proto.EncodePrivacy(proto.PrivacyState{URL: currentURL, Tier: uint8(tier), Scripts: n, Known: known, Needed: p.JavaScriptNeeded()}))
		return
	}
	var q proto.Pick
	if proto.DecodePrivacy(m.Payload, &q) != nil || len(q.Filter) > 8192 || q.X < -32768 || q.X > 32768 || q.Y < -32768 || q.Y > 32768 {
		r.Error("bad pick")
		return
	}
	reply := func(i engine.PickInfo, ok bool) {
		r.Reply(m.Kind, proto.EncodePrivacy(struct {
			Info engine.PickInfo
			OK   bool
		}{i, ok}))
	}
	info := func(i engine.PickInfo) { reply(i, i.OK) }
	boolean := func(ok bool) { reply(engine.PickInfo{}, ok) }
	switch q.Op {
	case "hover":
		p.PickerHover(q.X, q.Y, info)
	case "select":
		p.PickerSelect(q.X, q.Y, info)
	case "parent":
		if q.X < -1 || q.X > 1 {
			r.Error("bad parent")
			return
		}
		p.PickerParent(q.X, info)
	case "preview":
		p.PickerPreview(q.Filter, q.Hide, info)
	case "zap":
		p.PickerZap(q.X, q.Y, boolean)
	case "unzap":
		p.PickerUnzap(boolean)
	case "commit":
		p.PickerCommit(q.Filter)
		boolean(true)
	case "end":
		p.PickerEnd()
		boolean(true)
	case "unlock":
		p.PickerUnlockScroll()
		boolean(true)
	default:
		r.Error("bad pick operation")
	}
}
