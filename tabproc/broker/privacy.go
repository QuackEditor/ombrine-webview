package broker

import (
	"browser/contentblock"
	"browser/netload"
	"browser/profile"
	"net/url"
)

func (n *Net) Tier(u *url.URL) profile.JSTier {
	if n.SiteJSTier == nil {
		return profile.JSAllowed
	}
	t := n.SiteJSTier(u)
	if t > profile.JSAllowed {
		return profile.JSBlocked
	}
	return t
}

// ScriptAllowed uses browser-owned document and top-level records. A destination
// claim cannot grant scripting authority; fetch-and-eval remains a renderer risk.
func (n *Net) ScriptAllowed(d Doc, target *url.URL, dest netload.Destination) bool {
	if dest != netload.DestScript {
		return true
	}
	top, ok := n.Docs.Get(d.Top)
	if !ok {
		return false
	}
	switch n.Tier(top.URL) {
	case profile.JSBlocked:
		return false
	case profile.JSFirstParty:
		site := profile.SiteKey(top.URL)
		docSite := profile.SiteKey(d.URL)
		for i := 0; docSite == "" && d.Parent != 0 && i < MaxDocs; i++ {
			var ok bool
			d, ok = n.Docs.Get(d.Parent)
			if !ok {
				return false
			}
			docSite = profile.SiteKey(d.URL)
		}
		return site != "" && docSite == site && profile.SiteKey(target) == site
	}
	return true
}

// navScriptRefused reports a JavaScript response to a page's frame or
// document navigation that the tier of the document it would join (its
// parent's page, or its own site at top level) refuses.
func (n *Net) navScriptRefused(r NetRequest, resp *netload.Response) bool {
	mime, _ := netload.ParseMIMEType(resp.ContentType)
	if !mime.IsJavaScript() && !resp.MIMEType.IsJavaScript() {
		return false
	}
	if r.Dest == netload.DestIframe {
		parent, ok := n.Docs.Get(r.FrameParent)
		return !ok || !n.ScriptAllowed(parent, resp.URL, netload.DestScript)
	}
	return n.Tier(resp.URL) == profile.JSBlocked
}

// maxRulesDepth bounds the ancestors RulesFor matches for one document.
const maxRulesDepth = 16

func isLocalDocURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "data" || u.Scheme == "about" || u.Scheme == "blob")
}

// Rules never accepts an arbitrary host: it must name a live document in this
// broker. Its ancestors, flags and top-level setting come from browser records.
func (n *Net) Rules(raw string) (*contentblock.DocumentRules, error) { return n.RulesFor(raw, "") }
func (n *Net) RulesFor(raw, parentRaw string) (*contentblock.DocumentRules, error) {
	d, ok := n.Docs.Find(func(d Doc) bool { return d.URL != nil && d.URL.String() == raw })
	if !ok {
		// Local opaque documents are built before their renderer record exists.
		// Inherit only a browser-recorded parent's rules, never the claimed URL's
		// host (notably a forged blob: creator). No new network authority results.
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "data" && u.Scheme != "about" && u.Scheme != "blob" {
			return nil, ErrDenied
		}
		if parentRaw != "" {
			d, ok = n.Docs.Find(func(v Doc) bool { return v.URL != nil && v.URL.String() == parentRaw })
		}
		// A parent that is itself local and unrecorded (about:blank or
		// srcdoc frames share their creator's record): the tab's top
		// document, whose rules the tab may ask for anyway.
		if !ok && (parentRaw == "" || isLocalDocURL(parentRaw)) {
			d, ok = n.Docs.Top()
		}
		if !ok {
			return nil, ErrDenied
		}
	}
	top, ok := n.Docs.Get(d.Top)
	if !ok {
		return nil, ErrDenied
	}
	r := &contentblock.DocumentRules{Tier: n.Tier(top.URL)}
	pg := top.BlockPage
	if pg == nil {
		return r, nil
	}
	var chain []Doc
	for cur := d; ; {
		chain = append(chain, cur)
		if cur.Parent == 0 {
			break
		}
		// Frames nest at most 6 deep in the engine; a longer chain of
		// opaque records only makes the browser match again and again.
		if len(chain) >= maxRulesDepth {
			return nil, ErrDenied
		}
		var found bool
		cur, found = n.Docs.Get(cur.Parent)
		if !found {
			return nil, ErrDenied
		}
	}
	var flags contentblock.PageFlags
	var parent *url.URL
	var c *contentblock.Cosmetic
	for i := len(chain) - 1; i >= 0; i-- {
		u := chain[i].URL
		if u == nil || u.Scheme != "http" && u.Scheme != "https" {
			u = parent
		}
		c, flags = pg.CosmeticFor(u, parent, flags)
		if i == 0 {
			matched := c.MatchedRules()
			r.Selectors = matched.Selectors
			r.GenericSelectors = matched.GenericSelectors
			r.Scriptlets = pg.ScriptletsFor(u, parent, flags)
			if svc, ok := n.Loader.Blocker.(*contentblock.Service); ok && u != nil {
				r.Style = svc.UserStyle(u.Hostname())
			}
		}
		parent = u
	}
	r.Enabled = pg.Enabled()
	return r, nil
}

func (n *Net) ContentBlocking() (int, bool, bool, uint64) {
	n.mu.Lock()
	blockedDocument := n.failure.Kind == FailBlocked && n.failure.Browser && n.failure.gen == n.navGen
	n.mu.Unlock()
	if blockedDocument {
		return 1, true, true, 0
	}

	d, ok := n.Docs.Top()
	if !ok || d.BlockPage == nil {
		return 0, false, false, 0
	}
	p := d.BlockPage
	return int(p.Blocked()), p.Enabled(), true, p.ID()
}
