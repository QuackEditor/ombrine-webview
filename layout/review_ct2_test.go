package layout

// Regression tests from the second review round of the css-text fixes (#24).

import (
	"fmt"
	"strings"
	"testing"
)

func TestReviewCT2_JustifyRTLHangingSpace(t *testing.T) {
	// Bug 1: justifyGlyphs does not respect hp/hq, so on a justified RTL line
	// ending in ' ' + U+3000, the hanging ' ' glyph (visually first in the
	// reversed RTL part) is widened by +justify, shifting the word's glyphs
	// right into the middle of the line / onto the previous word!
	longWord := strings.Repeat("\u05D2", 40) // >200px so it wraps to line 2
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:200px;direction:rtl;text-align:justify}
</style>
<div id=j>&#x05D0; &#x05D1; &#x3000;%s</div>`, longWord)
	p := layoutHTML(t, html, 800, 600)
	b := findBox(p, "j")
	t.Logf("lines=%d", len(b.lines))
	ln := b.lines[0]
	for fi, fr := range ln.frags {
		txt := ""
		if fr.kind == fragText {
			txt = b.ifc.para[fr.start:fr.end]
		}
		t.Logf("frag %d: x=%.2f w=%.2f level=%d text=%q", fi, fr.x, fr.w, fr.level, txt)
		s := b.ifc.para[fr.cbase:]
		for gi, g := range fr.glyphs {
			t.Logf("  glyph %d: absX=%.2f (g.X=%.2f adv=%.2f) cluster=%d byte=%q", gi, fr.x+g.X, g.X, g.Advance, g.Cluster, s[g.Cluster])
		}
	}
	for _, fr := range ln.frags {
		if fr.kind == fragText && b.ifc.para[fr.start:fr.end] == "\u05D1 " {
			s := b.ifc.para[fr.cbase:]
			for _, g := range fr.glyphs {
				if int(g.Cluster) < len(s) && s[g.Cluster] != ' ' {
					absX := fr.x + g.X
					if absX > 5 {
						t.Errorf("REPRODUCED: RTL justified 'ב' drawn at absX=%.2f (fr.x=%.2f fr.w=%.2f), want ~0.00 (shifted +%.2fpx right by widened hanging space!)", absX, fr.x, fr.w, absX)
					}
				}
			}
		}
	}
}

func TestReviewCT2_JustifyLTRHangingGlyphAdvance(t *testing.T) {
	// Even in LTR, justifyGlyphs widens the hanging space glyph inside the
	// hanging part, so sum(glyph.Advance) exceeds fr.w and shifts any glyph
	// after that space in the same fragment (e.g. U+3000 in nowrap or
	// U+1680 in pre-wrap) far past fr.x+fr.w!
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:200px;text-align-last:justify;white-space:nowrap}
.pw{white-space:pre-wrap}
</style>
<div id=nw>A B &#x3000;</div>
<div id=pw class=pw>A B &#x1680;</div>
<div id=wrap style="white-space:normal;text-align:justify;text-align-last:auto">A B &#x3000;CCCCCCCCCCCCCCCCCCCC</div>`, 800, 600)
	for _, id := range []string{"nw", "pw", "wrap"} {
		b := findBox(p, id)
		ln := b.lines[0]
		t.Logf("#%s: frags=%d", id, len(ln.frags))
		for fi, fr := range ln.frags {
			if fr.kind != fragText {
				continue
			}
			txt := b.ifc.para[fr.start:fr.end]
			var sumAdv float64
			for _, g := range fr.glyphs {
				sumAdv += g.Advance
			}
			t.Logf("  frag %d: x=%.2f w=%.2f sumAdv=%.2f text=%q", fi, fr.x, fr.w, sumAdv, txt)
			if sumAdv > fr.w+5 {
				t.Errorf("REPRODUCED (#%s): frag %q sum(glyph.Advance)=%.2f exceeds fr.w=%.2f by %.2fpx", id, txt, sumAdv, fr.w, sumAdv-fr.w)
			}
		}
	}
}

func TestReviewCT2_VisuallyFirstEmptyTrimmedPartRTL(t *testing.T) {
	// Bug 2: visuallyFirst treats an empty trimmed itText part (from==to, w==0)
	// as real content before hpLast, skipping offset -= hangW and pushing the
	// entire RTL line right by hangW (overflowing the right edge of the box!).
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:100px;direction:rtl}
</style>
<div id=wrap><span>&#x05D0;&#x05D0;&#x05D0;&#x05D0;&#x3000;</span> <span>&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;&#x05D1;</span></div>
<div id=end><span>AAAA&#x3000;</span> </div>`, 800, 600)

	for _, id := range []string{"wrap", "end"} {
		b := findBox(p, id)
		ln := b.lines[0]
		t.Logf("#%s (box W=100.00): line0 frags=%d", id, len(ln.frags))
		maxRight := 0.0
		for fi, fr := range ln.frags {
			txt := ""
			if fr.kind == fragText {
				txt = b.ifc.para[fr.start:fr.end]
				if fr.x+fr.w > maxRight {
					maxRight = fr.x + fr.w
				}
			}
			t.Logf("  frag %d: kind=%d x=%.2f w=%.2f right=%.2f level=%d text=%q", fi, fr.kind, fr.x, fr.w, fr.x+fr.w, fr.level, txt)
		}
		if maxRight > 101 {
			t.Errorf("REPRODUCED: #%s text right edge = %.2f overflows 100px RTL box (visuallyFirst blocked by empty trimmed space part!)", id, maxRight)
		}
	}
}

func TestReviewCT2_RTLMixedLevelHanging(t *testing.T) {
	// Bug 3: RTL line with <span dir="ltr">AAAA </span>&#x3000;בבבב...:
	// hangW includes both level-1 U+3000 (on the left) and level-2 ' ' (on the right),
	// then offset -= hangW shifts the whole line left by BOTH, so "AAAA" overflows left!
	p0 := layoutHTML(t, `<!doctype html><style>body{margin:0}div{font:20px/20px monospace;width:max-content}</style><div id=ref>AAAA</div>`, 800, 600)
	w4 := p0.box("ref").W()
	longHeb := strings.Repeat("\u05D1", 30)
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:%.2fpx;direction:rtl}
</style>
<div id=mix><span dir=ltr>AAAA </span>&#x3000;%s</div>`, w4, longHeb)
	p := layoutHTML(t, html, 800, 600)
	b := findBox(p, "mix")
	t.Logf("#mix (avail=%.2f): lines=%d", w4, len(b.lines))
	ln := b.lines[0]
	for fi, fr := range ln.frags {
		txt := ""
		if fr.kind == fragText {
			txt = b.ifc.para[fr.start:fr.end]
		}
		t.Logf("  frag %d: kind=%d x=%.2f w=%.2f right=%.2f level=%d text=%q", fi, fr.kind, fr.x, fr.w, fr.x+fr.w, fr.level, txt)
		if fr.kind == fragText && txt == "AAAA " && fr.x < -1 {
			t.Errorf("REPRODUCED: 'AAAA ' shifted left to x=%.2f (overflowing left edge of %.2fpx box!)", fr.x, w4)
		}
	}
}

func TestReviewCT2_AllHangNegativeMargin(t *testing.T) {
	// Bug 4: allHang uses segW - segTrail <= eps, which triggers spuriously when
	// a negative inline margin cancels out non-hanging text width, letting an
	// overflowing segment stay on line 1 instead of wrapping.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace}
#ref{width:max-content}
</style>
<div id=ref>BBB</div>`, 800, 600)
	w3 := p.box("ref").W()
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:%.2fpx}
</style>
<div id=neg>BBB <span style="margin-left:-40px">AAA </span>CCC</div>`, w3+4)
	p2 := layoutHTML(t, html, 800, 600)
	b := findBox(p2, "neg")
	t.Logf("w3=%.2f avail=%.2f lines=%d", w3, w3+4, len(b.lines))
	for li, ln := range b.lines {
		t.Logf("  line %d: width=%.2f", li, ln.width)
		for fi, fr := range ln.frags {
			if fr.kind == fragText {
				t.Logf("    frag %d: x=%.2f w=%.2f text=%q", fi, fr.x, fr.w, b.ifc.para[fr.start:fr.end])
			}
		}
	}
	if len(b.lines) > 0 && b.lines[0].width > w3+4+1 {
		t.Errorf("REPRODUCED: line 0 width=%.2f overflows avail=%.2f because negative margin triggered allHang", b.lines[0].width, w3+4)
	}
}

func TestReviewCT2_HangingSpaceAfterWbr(t *testing.T) {
	// Check segContent==false space segment after hanging U+3000 + <wbr>
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap}
#ref{width:max-content}
</style>
<div id=ref>AAA</div>`, 800, 600)
	w3 := p.box("ref").W()
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;width:%.2fpx}
</style>
<div id=w>AAA&#x3000;<wbr> </div>`, w3)
	p2 := layoutHTML(t, html, 800, 600)
	b := findBox(p2, "w")
	t.Logf("#w (avail=%.2f): lines=%d", w3, len(b.lines))
	if len(b.lines) != 1 {
		t.Errorf("REPRODUCED: #w wrapped to %d lines (segContent=false prevented allHang)", len(b.lines))
	}
}
