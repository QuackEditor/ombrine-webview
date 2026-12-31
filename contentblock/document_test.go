package contentblock

import (
	"slices"
	"testing"
)

func TestDocumentRulesSelection(t *testing.T) {
	b := NewBuilder()
	b.AddList("test", []byte("##.generic\nexample.com#@#.generic\n##.keyed > span\nexample.com##.specific\nother.org##.secret\nexample.com##div:has-text(consent)\nexample.com##body:style(overflow:auto!important)"))
	e := b.Build()
	sels := e.Cosmetic("example.com", PageFlags{}).DocumentSelectors()
	if slices.Contains(sels, ".generic") || slices.Contains(sels, ".secret") {
		t.Fatal("exception or other host leaked", sels)
	}
	if !slices.Contains(sels, ".specific") || !slices.Contains(sels, ".keyed > span") {
		t.Fatal("missing applicable selectors", sels)
	}
	c := (&DocumentRules{Selectors: sels}).Cosmetic()
	if len(c.Procedurals()) != 1 || len(c.styles) != 1 {
		t.Fatalf("procedural/style reconstruction: %v / %v", len(c.Procedurals()), len(c.styles))
	}
	if !slices.Contains(c.DocumentSelectors(), ".specific") {
		t.Fatal("missing reconstructed selector")
	}
}
