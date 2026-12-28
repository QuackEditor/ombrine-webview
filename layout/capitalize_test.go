package layout

import (
	"testing"

	"browser/css"
)

func TestCapitalizeEnclosedSymbols(t *testing.T) {
	if got := transformText("ⓐⓑⓒ hello", css.TextTransformCapitalize); got != "ⓐⓑⓒ Hello" {
		t.Errorf("got %q", got)
	}
}

// Letter numbers (category Nl, such as small Roman numerals) are letters
// for capitalize; ⅰ titlecases to Ⅰ.
func TestCapitalizeLetterNumbers(t *testing.T) {
	if got := transformText("ⅰⅰⅰ ⅽⅾ 2nd", css.TextTransformCapitalize); got != "Ⅰⅰⅰ Ⅽⅾ 2nd" {
		t.Errorf("got %q", got)
	}
}
