//go:build !quack

package engine

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"browser/internal/i18n"
)

// DOMInspector represents a single tab process. The host assigns Session,
// never reusing it for a replacement process. No call blocks the UI loop.
type DOMInspector interface {
	DOMSession() uint64
	InspectDOM(context.Context, DOMQuery) (DOMResult, bool)
	MarkDOM(DOMMark)
	URL() string
}

type DOMQuery struct {
	Client        uint64
	Collapsed     []string
	Ref, Selector string
	Anchor        string
	All           bool
	Commit        uint64
}

// Only detached data crosses the boundary. In particular there are no
// editor objects, HTML, page links, inline drafts or script handles here.
type DOMResult struct {
	Commit                     uint64
	Ref                        string
	Internal, Invalid, Missing bool
	Tree                       *inspectDOMView
	Path, Children             []inspectNodeLink
	Attrs                      []inspectAttr
	Style                      []inspectProp
	MoreChildren, MoreAttrs    int
	Rendered                   bool
	Box                        AgentBox
}

type DOMMark struct {
	Ref                   string
	Token, Commit, Client uint64
}

var domMarkSeq atomic.Uint64

func remoteDOM(t InspectTarget) DOMInspector {
	if r, ok := t.(interface{ RemoteDOM() DOMInspector }); ok {
		return r.RemoteDOM()
	}
	return nil
}

func domPrefix(r DOMInspector) string { return "r" + strconv.FormatUint(r.DOMSession(), 10) + "." }

func domLocalRef(r DOMInspector, ref string) string {
	if r != nil {
		if raw, ok := strings.CutPrefix(ref, domPrefix(r)); ok && inspectRefOK(raw) {
			return raw
		}
	}
	return ""
}

func inspectSelectionOK(ref string) bool {
	if inspectRefOK(ref) {
		return true
	}
	if len(ref) > 34 || !strings.HasPrefix(ref, "r") {
		return false
	}
	id, raw, ok := strings.Cut(ref[1:], ".")
	_, err := strconv.ParseUint(id, 10, 64)
	return ok && err == nil && inspectRefOK(raw)
}

// ScopedDOMRef binds a menu result to the process which resolved it.
func ScopedDOMRef(r DOMInspector, ref string) string {
	if !inspectRefOK(ref) {
		return ""
	}
	return domPrefix(r) + ref
}

// InspectDOMQuery runs on the tab's page loop. The callback must not block.
func (p *Page) InspectDOMQuery(q DOMQuery, reply func(DOMResult)) {
	until := time.Now().Add(inspectSnapTimeout)
	if !p.post("internal-page", func() {
		v := DOMResult{Commit: p.AgentGeneration()}
		defer func() { reply(v) }()
		if p.cur == nil || q.Client != 0 && p.cur.client != q.Client || agentInternal(p.cur) || time.Now().After(until) {
			v.Internal = true
			return
		}
		d := &Doc{ds: p.cur}
		switch {
		case q.Selector != "":
			if q.Commit != v.Commit || len(q.Selector) > 1024 {
				return
			}
			nodes, err := d.AgentQuery(q.Selector, 1)
			if err != nil {
				v.Invalid = true
			} else if len(nodes) > 0 {
				v.Ref = d.AgentRef(nodes[0])
			}
		case q.Ref == "":
			if q.Commit != v.Commit {
				q.Anchor = ""
				q.Collapsed = nil
			}
			v.Tree = inspectDOM(d, q.Anchor, q.Collapsed)
		case inspectRefOK(q.Ref):
			v.Ref = q.Ref
			e := inspectTake(d, q.Ref, q.All).El
			if e == nil {
				v.Missing = true
				return
			}
			v.Path, v.Children, v.Attrs, v.Style = e.Path, e.Children, e.Attrs, e.Style
			v.MoreChildren, v.MoreAttrs = e.MoreChildren, e.MoreAttrs
			v.Rendered, v.Box = e.Rendered, e.Box
		}
	}) {
		reply(DOMResult{Internal: true})
	}
}

func (p *Page) MarkDOM(m DOMMark) {
	p.post("internal-page", func() {
		ds := p.cur
		if ds == nil || m.Client != 0 && ds.client != m.Client || m.Token == 0 || agentInternal(ds) {
			return
		}
		if m.Ref == "" {
			if ds.inspectMark == nil || ds.inspectMark.token != m.Token {
				return
			}
			ds.inspectMark = nil
		} else {
			if p.AgentGeneration() != m.Commit || !inspectRefOK(m.Ref) {
				return
			}
			ds.inspectMark = &inspectMark{page: p, ref: m.Ref, token: m.Token}
		}
		p.dirty = true
	})
}

// Treat every field as untrusted. Use the broker's address and local
// strings for status. Only the browser can construct a scoped node ref.
func remoteSnapshot(ctx context.Context, r DOMInspector, ref string, all bool, anchor string, previous uint64, collapsed []string) inspectSnap {
	s := inspectSnap{remote: r, View: "element", ElRef: ref, ElAll: all, URL: inspectText(r.URL(), 2048)}
	raw := domLocalRef(r, ref)
	if ref != "" && raw == "" {
		s.Answered = true
		s.ElErr = i18n.T("inspectpage.el_gone", "The element is no longer in the page (it was removed, or the page navigated). Right-click an element in the page and choose Inspect.")
		return s
	}
	q := DOMQuery{Ref: raw, All: all, Anchor: anchor, Commit: previous, Collapsed: collapsed}
	v, ok := r.InspectDOM(ctx, q)
	if !ok {
		return s
	}
	s.commit, s.Internal = v.Commit, v.Internal
	prefix := domPrefix(r)
	switch {
	case v.Internal:
	case raw == "":
		tree := v.Tree
		if tree == nil || tree.Start < 1 || tree.Start > inspectDOMWalk || len(tree.Rows) > inspectDOMRows {
			return s
		}
		if tree.Start > 1 && (previous != v.Commit || len(tree.Rows) == 0 || tree.Rows[0].Ref != anchor) {
			return s
		}
		tree.Prev = max(1, tree.Start-inspectDOMRows)
		if tree.Prev > 1 {
			if !inspectRefOK(tree.PrevRef) {
				return s
			}
			tree.PrevRef = prefix + tree.PrevRef
		} else {
			tree.PrevRef = ""
		}
		if tree.Next != 0 {
			if len(tree.Rows) != inspectDOMRows || tree.Next != tree.Start+inspectDOMRows || tree.Next > inspectDOMWalk || !inspectRefOK(tree.NextRef) {
				return s
			}
			tree.NextRef = prefix + tree.NextRef
		} else {
			tree.NextRef = ""
		}
		for i := range tree.Rows {
			row := &tree.Rows[i]
			if !inspectRefOK(row.Ref) || row.Depth < 0 || row.Depth > inspectDOMWalk {
				return s
			}
			row.Ref, row.Label = prefix+row.Ref, agentClean(row.Label, 112)
		}
		s.DOM = tree
	case v.Ref != raw:
		return s
	case v.Missing:
		s.ElErr = i18n.T("inspectpage.el_gone", "The element is no longer in the page (it was removed, or the page navigated). Right-click an element in the page and choose Inspect.")
	default:
		if len(v.Path) > inspectMaxPath+1 || len(v.Children) > inspectMaxChildren || len(v.Attrs) > inspectMaxAttrs || len(v.Style) > inspectMaxStyleRows {
			return s
		}
		e := &inspectElem{Ref: ref, ReadOnly: true, Box: v.Box, Rendered: v.Rendered, Path: v.Path, Children: v.Children, Attrs: v.Attrs, Style: v.Style, MoreChildren: max(0, v.MoreChildren), MoreAttrs: max(0, v.MoreAttrs)}
		for _, links := range [][]inspectNodeLink{e.Path, e.Children} {
			for i := range links {
				l := &links[i]
				l.Label = agentClean(l.Label, 100)
				if l.Ref != "" {
					if !inspectRefOK(l.Ref) {
						return s
					}
					l.Ref = prefix + l.Ref
				}
				l.Cur = l.Ref == ref
				if l.Cur {
					e.Label = l.Label
				}
			}
		}
		for i, a := range e.Attrs {
			e.Attrs[i] = inspectAttr{agentClean(a.Name, 128), inspectText(a.Value, 4096)}
		}
		for i, p := range e.Style {
			e.Style[i] = inspectProp{agentClean(p.Name, 128), inspectText(p.Value, 4096)}
		}
		s.El = e
	}
	s.Answered = true
	return s
}
