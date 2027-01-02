//go:build !quack

package engine

import (
	"net/url"
	"slices"
	"strconv"

	"browser/dom"
)

const (
	inspectDOMRows  = 80
	inspectDOMWalk  = 16384
	inspectDOMFolds = 512
)

type inspectDOMRow struct {
	Ref, Label        string
	Depth             int
	Branch, Collapsed bool
}

func (r inspectDOMRow) Indent() int { return min(r.Depth, 16) * 12 }

type inspectDOMView struct {
	Rows              []inspectDOMRow
	Start, Prev, Next int
	PrevRef, NextRef  string
	Limited           bool
}

// A frame contributes only its installed live document. Use the owning
// document for nested frames, including frames inside a shadow tree.
func inspectFrame(ds *docState, n *dom.Node) *docState {
	if ds == nil {
		return nil
	}
	child := ds.frames[n]
	if child == nil || child.unloaded || child.doc == nil || child.parent != ds || child.frameEl != n || agentInternal(child) {
		return nil
	}
	return child
}

// A stack of sibling lists keeps the walk iterative even on very deep
// pages. Charge skipped text and comments to the same budget as elements.
// Shadow children precede light children. Slots never duplicate light DOM.
func inspectDOM(d *Doc, anchor string, collapsed []string) *inspectDOMView {
	if d.ds == nil || d.ds.doc == nil || agentInternal(d.ds) {
		return nil
	}
	// Do not persist row offsets across mutations. If the requested node
	// vanished, the first page is always reachable.
	var seek *dom.Node
	if inspectRefOK(anchor) {
		if id, err := strconv.Atoi(anchor[1:]); err == nil {
			seek = d.ds.p.agent.refs.node(id)
		}
	}
	var behind [inspectDOMRows]*dom.Node
	v := &inspectDOMView{Start: 1, Prev: 1}
	folded := make(map[*dom.Node]bool, len(collapsed))
	for _, ref := range collapsed {
		if inspectRefOK(ref) {
			if id, err := strconv.Atoi(ref[1:]); err == nil {
				if n := d.ds.p.agent.refs.node(id); n != nil {
					folded[n] = true
				}
			}
		}
	}
	type list struct {
		ds     *docState
		n      *dom.Node
		depth  int
		prefix string
	}
	stack := []list{{ds: d.ds, n: d.ds.doc.FirstChild}}
	index, left := 0, inspectDOMWalk
	// Find the first element in a sibling list without scanning it twice.
	first := func(n *dom.Node) *dom.Node {
		for n != nil && n.Type != dom.ElementNode {
			if left == 0 {
				v.Limited = true
				return nil
			}
			left--
			n = n.NextSibling
		}
		return n
	}
	for len(stack) > 0 && !v.Limited {
		i := len(stack) - 1
		item := stack[i]
		stack = stack[:i]
		n := first(item.n)
		if n == nil {
			continue
		}
		if left == 0 {
			v.Limited = true
			break
		}
		left--
		index++
		if len(v.Rows) == inspectDOMRows {
			v.Next = index
			v.NextRef = d.AgentRef(n)
			break
		}
		if n.NextSibling != nil {
			stack = append(stack, list{item.ds, n.NextSibling, item.depth, item.prefix})
		}
		before := len(stack)
		if c := first(n.FirstChild); c != nil {
			stack = append(stack, list{item.ds, c, item.depth + 1, ""})
		}
		if frame := inspectFrame(item.ds, n); frame != nil {
			if c := first(frame.doc.FirstChild); c != nil {
				stack = append(stack, list{frame, c, item.depth + 1, "#document › "})
			}
		}
		if sr := n.ShadowRoot(); sr != nil {
			if c := first(sr.FirstChild); c != nil {
				stack = append(stack, list{item.ds, c, item.depth + 1, "#shadow-root (" + sr.Shadow().Mode.String() + ") › "})
			}
		}
		branch := len(stack) > before
		closed := branch && folded[n]
		if closed {
			stack = stack[:before]
		}
		if seek != nil {
			if n != seek {
				behind[(index-1)%inspectDOMRows] = n
				continue
			}
			seek = nil
			v.Start = index
			v.Prev = max(1, index-inspectDOMRows)
			if v.Prev > 1 {
				v.PrevRef = d.AgentRef(behind[(index-1)%inspectDOMRows])
			}
		}
		v.Rows = append(v.Rows, inspectDOMRow{Ref: d.AgentRef(n), Label: item.prefix + inspectLabel(n), Depth: item.depth, Branch: branch, Collapsed: closed})
	}
	if seek != nil {
		// Detached or hidden behind a folded ancestor. Retry at most once.
		return inspectDOM(d, "", collapsed)
	}
	return v
}

// Only the disclosure button of a displayed branch can change the fold
// state. Keep process prefixes on the inspector loop, never on the wire.
func (st *inspectDoc) toggleDOM(ref string) {
	v := st.snap.DOM
	if v == nil {
		return
	}
	for _, row := range v.Rows {
		if row.Ref != ref || !row.Branch {
			continue
		}
		i := slices.Index(st.domCollapsed, ref)
		if row.Collapsed && i >= 0 {
			st.domCollapsed = slices.Delete(st.domCollapsed, i, i+1)
		} else if !row.Collapsed && i < 0 {
			if len(st.domCollapsed) == inspectDOMFolds {
				st.domCollapsed = slices.Delete(st.domCollapsed, 0, 1)
			}
			st.domCollapsed = append(st.domCollapsed, ref)
		}
		st.cancelFind()
		return
	}
}

func (st *inspectDoc) collapsedRefs(remote DOMInspector) []string {
	if st.snap.remote != remote {
		return nil
	}
	if remote == nil {
		return slices.Clone(st.domCollapsed)
	}
	refs := make([]string, 0, len(st.domCollapsed))
	for _, ref := range st.domCollapsed {
		if raw := domLocalRef(remote, ref); raw != "" {
			refs = append(refs, raw)
		}
	}
	return refs
}

func (v *inspectDOMView) contains(ref string) bool {
	if v != nil {
		for _, row := range v.Rows {
			if row.Ref == ref {
				return true
			}
		}
	}
	return false
}

func (v *inspectDOMView) signature(h *fnvHash) {
	if v == nil {
		return
	}
	h.int(int64(v.Start))
	h.int(int64(v.Next))
	h.bool(v.Limited)
	h.str(v.PrevRef)
	h.str(v.NextRef)
	for _, row := range v.Rows {
		h.str(row.Ref)
		h.str(row.Label)
		h.int(int64(row.Depth))
		h.bool(row.Branch, row.Collapsed)
	}
}

func (st *inspectDoc) domAction(q url.Values) {
	if st == nil || inspectViewName(q) != "element" || q.Get("document") != strconv.FormatUint(st.document, 10) {
		return
	}
	st.cancelFind()
	if q.Has("el") {
		q.Del("el")
		return
	}
	v := st.snap.DOM
	if v == nil {
		return
	}
	if start, err := strconv.Atoi(lastValue(q["row"])); err == nil && start > 0 && (start == v.Prev || start == v.Next) {
		if start == v.Next {
			st.domAnchor = v.NextRef
		} else {
			st.domAnchor = v.PrevRef
		}
	}
}

const inspectDOMHTML = `
{{if .El}}<form class="bar" method="post" action="about:inspect"><input type="hidden" name="op" value="dom"><input type="hidden" name="document" value="{{.Document}}"><button type="submit">‹ DOM</button></form>{{end}}
{{with .DOM}}
<form class="bar" method="post" action="about:inspect">
<input type="hidden" name="op" value="dom"><input type="hidden" name="document" value="{{$.Document}}">
<h2>DOM</h2>
{{if gt .Start 1}}<button type="submit" name="row" value="{{.Prev}}">{{T "inspectpage.previous" "Previous"}}</button>{{end}}
{{if .Next}}<button type="submit" name="row" value="{{.Next}}">{{T "inspectpage.next" "Next"}}</button>{{end}}
</form>
{{if .Limited}}<p class="warn">{{T "inspectax.limited" "Partial list. The inspector reached its page or display limit."}}</p>{{end}}
<form method="post" action="about:inspect"><input type="hidden" name="op" value="sel"><input type="hidden" name="document" value="{{$.Document}}">
{{range .Rows}}<div class="kids" style="padding-left:{{.Indent}}px">
{{if .Branch}}<button type="submit" name="branch" value="{{.Ref}}" aria-label="{{.Label}}" aria-expanded="{{if .Collapsed}}false{{else}}true{{end}}" style="width:22px">{{if .Collapsed}}▸{{else}}▾{{end}}</button>{{else}}<span style="width:22px"></span>{{end}}
<button type="submit" name="el" value="{{.Ref}}">{{.Label}}</button></div>{{end}}
</form>{{end}}
`
