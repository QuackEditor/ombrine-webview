package contentblock

import (
	"browser/profile"
	"strings"
)

// DocumentRules contains only rules selected for one browser-recorded document.
// It carries no list names, source lists, exceptions or rules for other hosts.
type JSFixups struct{ LazyImages, EmptyShell bool }

type DocumentRules struct {
	Fixups           *JSFixups
	Tier             profile.JSTier
	Enabled          bool
	Selectors        []string
	GenericSelectors []string
	Scriptlets       []Scriptlet
	Style            string
}

// DocumentSelectors includes applicable keyed generic rules even before parsing.
func (c *Cosmetic) DocumentSelectors() []string {
	r := c.MatchedRules()
	return append(r.Selectors, r.GenericSelectors...)
}

// MatchedRules preserves the lazy generic selector index and the eagerly
// installed site selectors. Exceptions are already resolved in the browser.
func (c *Cosmetic) MatchedRules() *DocumentRules {
	r := &DocumentRules{}
	if c == nil {
		return r
	}
	seen := map[string]bool{}
	bytes, count := 0, 0
	add := func(dst *[]string, s string) bool {
		if seen[s] {
			return true
		}
		if count >= 100000 || bytes+len(s) > 4<<20 {
			return false
		}
		seen[s] = true
		bytes += len(s)
		count++
		*dst = append(*dst, s)
		return true
	}
	for _, id := range c.specific {
		if !add(&r.Selectors, c.e.selector(id)) {
			return r
		}
	}
	for _, p := range c.procs {
		if !add(&r.Selectors, p.Text()) {
			return r
		}
	}
	for _, p := range c.styles {
		if !add(&r.Selectors, p.Text()) {
			return r
		}
	}
	if c.generic {
		for _, id := range c.e.cos.generic {
			if !c.genOff(id) && !add(&r.GenericSelectors, c.e.selector(id)) {
				return r
			}
		}
		for _, id := range c.e.cos.keyIDs {
			if !c.genOff(id) && !add(&r.GenericSelectors, c.e.selector(id)) {
				return r
			}
		}
	}
	return r
}

// Cosmetic reconstructs a document-local index, with no source filter lists.
func (r *DocumentRules) Cosmetic() *Cosmetic {
	b := NewBuilder()
	var text strings.Builder
	for _, s := range r.Selectors {
		text.WriteString("document.invalid##")
		text.WriteString(s)
		text.WriteByte('\n')
	}
	for _, s := range r.GenericSelectors {
		text.WriteString("##")
		text.WriteString(s)
		text.WriteByte('\n')
	}
	b.AddList("document", []byte(text.String()))
	return b.Build().Cosmetic("document.invalid", PageFlags{})
}

// DocumentPage supplies the engine's collapse/picker bookkeeping only. Network
// decisions and counts stay in the browser's broker.
func (r *DocumentRules) DocumentPage() *Page { return &Page{enabled: r.Enabled} }
