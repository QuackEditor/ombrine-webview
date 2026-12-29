package layout

import (
	"testing"

	"browser/css"
	"browser/dom"
)

func TestCapitalizeEnclosedSymbols(t *testing.T) {
	if got := transformText("ⓐⓑⓒ hello", css.TextTransformCapitalize, nil); got != "ⓐⓑⓒ Hello" {
		t.Errorf("got %q", got)
	}
}

// Letter numbers (category Nl, such as small Roman numerals) are letters
// for capitalize; ⅰ titlecases to Ⅰ.
func TestCapitalizeLetterNumbers(t *testing.T) {
	if got := transformText("ⅰⅰⅰ ⅽⅾ 2nd", css.TextTransformCapitalize, nil); got != "Ⅰⅰⅰ Ⅽⅾ 2nd" {
		t.Errorf("got %q", got)
	}
}

// Uppercase and lowercase use the full case mappings and the content
// language's tailorings (CSS Text 3 §2.1).
func TestChangeCase(t *testing.T) {
	el := func(lang string) *dom.Node {
		d := dom.NewDocument()
		e := d.CreateElement("span")
		if lang != "" {
			e.SetAttribute("lang", lang)
		}
		return e
	}
	for _, c := range []struct {
		in, lang string
		upper    bool
		want     string
	}{
		{"straße", "de", true, "STRASSE"},
		{"ﬁx", "", true, "FIX"},
		{"ΟΔΟΣ", "", false, "οδος"},
		{"ΟΔΟΣ ΚΑΙ", "", false, "οδος και"},
		{"istanbul", "tr", true, "İSTANBUL"},
		{"ISTANBUL", "tr", false, "ıstanbul"},
		{"istanbul", "en", true, "ISTANBUL"},
		{"hello", "", true, "HELLO"},
	} {
		if got := changeCase(c.in, c.upper, el(c.lang)); got != c.want {
			t.Errorf("changeCase(%q, %v, lang %q) = %q, want %q", c.in, c.upper, c.lang, got, c.want)
		}
	}
}
