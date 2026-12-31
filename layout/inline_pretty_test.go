package layout

import (
	"strings"
	"testing"
)

func TestTextWrapPretty(t *testing.T) {
	// At 170px the first three words just fit. Chromium moves "three"
	// down when "four" would be alone on a short last line.
	const words = "one two three four"
	const pretty = "one two|three four"
	for _, tc := range []struct {
		name, style, text, want string
	}{
		{"auto", "text-wrap:wrap", words, "one two three|four"},
		{"shorthand", "text-wrap:pretty", words, pretty},
		{"inherited", "", words, pretty},
		{"longhand", "text-wrap-style:pretty", "one two <span>thr</span>ee four", pretty},
		{"nowrap", "text-wrap:nowrap pretty", words, words},
		{"inline nowrap", "", "one <span style='white-space:nowrap'>two three</span> four", "one two three|four"},
		{"no room", "", "a b cccccccccc four", "a b cccccccccc|four"},
		{"two final words", "", "one two three a b", "one two three|a b"},
		{"long final word", "", "one two three birds", "one two three|birds"},
		{"single line", "", "one two three", "one two three"},
		{"forced", "", words + "<br>" + words, pretty + "|" + pretty},
		{"pre-line", "white-space:pre-line", words + "\n" + words, pretty + "|" + pretty},
		{"indent", "text-indent:10px", words, pretty},
		{"float", "", "<span style='float:left;width:5px;height:7px'></span>" + words, pretty},
		{"clamp", "display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2", words, pretty},
		{"three lines", "width:245px", "The quick brown fox jumps over the lazy dog", "The quick brown|fox jumps over the|lazy dog"},
		{"long paragraph", "width:160px", "A tiny little sentence for testing this feature in a real browser like this one.", "A tiny little|sentence for|testing this|feature|in a real|browser like|this one."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := layoutHTML(t, reset+`<style>body{text-wrap:pretty}div{font:20px/24px monospace;width:170px}</style><div id=p style="`+tc.style+`">`+tc.text+`</div>`, 800, 600)
			b := findBox(p, "p")
			var lines []string
			for _, ln := range b.lines {
				var s strings.Builder
				for _, fr := range ln.frags {
					if fr.kind == fragText {
						s.WriteString(b.ifc.para[fr.start:fr.end])
					}
				}
				lines = append(lines, s.String())
			}
			if got := strings.Join(lines, "|"); got != tc.want {
				t.Errorf("lines = %q, want %q", got, tc.want)
			}
		})
	}
}
