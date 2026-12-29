package layout

// Regression tests from the review of the css-text fixes (#24).

import (
	"fmt"
	"strings"
	"testing"

	"browser/css"
	"browser/dom"
	"browser/gfx/text"
)

func findBox(p *page, id string) *Box {
	n := p.doc.GetElementByID(id)
	if n == nil {
		p.t.Fatalf("no element #%s", id)
	}
	var walk func(*Box) *Box
	walk = func(b *Box) *Box {
		if b == nil {
			return nil
		}
		if b.Node == n && b.pseudo == css.PseudoNone {
			return b
		}
		for _, c := range b.Kids {
			if r := walk(c); r != nil {
				return r
			}
		}
		return nil
	}
	b := walk(p.tr.Root)
	if b == nil {
		p.t.Fatalf("no box for #%s", id)
	}
	return b
}

func TestReviewCT1_HangingMultiSpaceWrap(t *testing.T) {
	// Bug 3A: consecutive U+2000..U+200A / U+205F (class BA) or ' ' + U+3000
	// wraps onto a second line even inside a width: max-content box sized by ifcMinMax!
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace}
.mc{width:max-content}
</style>
<div id=one class=mc>AAA&#x3000;</div>
<div id=two class=mc>AAA&#x3000;&#x3000;</div>
<div id=sp_ideo class=mc>AAA &#x3000;</div>
<div id=en2 class=mc>AAA&#x2002;&#x2002;</div>
<div id=en4 class=mc>AAA&#x2002;&#x2002;&#x2002;&#x2002;</div>
<div id=em2 class=mc>AAA&#x2003;&#x2003;</div>
<div id=ideo_sp_ideo class=mc>AAA&#x3000; &#x3000;</div>`, 800, 600)

	for _, id := range []string{"one", "two", "sp_ideo", "en2", "en4", "em2", "ideo_sp_ideo"} {
		r := p.box(id)
		b := findBox(p, id)
		t.Logf("#%s: W=%.2f H=%.2f lines=%d", id, r.W(), r.H(), len(b.lines))
	}
	for _, id := range []string{"sp_ideo", "en2", "en4", "em2", "ideo_sp_ideo"} {
		if got := len(findBox(p, id).lines); got != 1 {
			t.Errorf("REPRODUCED Bug 3A (#%s): wrapped to %d lines (H=%.1f), want 1", id, got, p.box(id).H())
		}
	}
}

func TestReviewCT1_HangingEllipsis(t *testing.T) {
	// Bug 3B: text-overflow: ellipsis fires when only hanging U+3000 extends past avail.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace}
#ref{width:max-content}
</style>
<div id=ref>AAAA</div>`, 800, 600)
	w4 := p.box("ref").W()
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:%.2fpx;overflow:hidden;text-overflow:ellipsis}
.nw{white-space:nowrap}
</style>
<div id=nw class=nw>AAAA&#x3000;</div>
<div id=wrap>AAAA&#x3000;BBBB</div>`, w4)
	p2 := layoutHTML(t, html, 800, 600)
	for _, id := range []string{"nw", "wrap"} {
		b := findBox(p2, id)
		hasEll := len(b.lines) > 0 && lineHasEllipsis(b.lines[0])
		t.Logf("#%s (avail=%.2f): lines=%d line0.width=%.2f hasEllipsis=%v", id, w4, len(b.lines), b.lines[0].width, hasEll)
		if hasEll {
			t.Errorf("REPRODUCED Bug 3B: #%s spuriously ellipsized despite non-hanging content fitting avail=%.2f", id, w4)
		}
	}
}

func TestReviewCT1_RTLSoftWrapHanging(t *testing.T) {
	// Bug 3C: RTL block with soft-wrapped LTR text ending in U+3000 shifts LTR text left by hangW.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace}
#ref{width:max-content}
</style>
<div id=ref>AAAA</div>`, 800, 600)
	w4 := p.box("ref").W()
	avail := w4 + 10
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:%.2fpx;direction:rtl}
</style>
<div id=end>AAAA&#x3000;</div>
<div id=soft>AAAA&#x3000;BBBB</div>
<div id=tight style="width:%.2fpx">AAAA&#x3000;BBBB</div>`, avail, w4)
	p2 := layoutHTML(t, html, 800, 600)
	for _, id := range []string{"end", "soft", "tight"} {
		r := p2.box(id)
		b := findBox(p2, id)
		t.Logf("#%s (W=%.2f): lines=%d", id, r.W(), len(b.lines))
		for li, ln := range b.lines {
			for fi, fr := range ln.frags {
				txt := ""
				if fr.kind == fragText {
					txt = b.ifc.para[fr.start:fr.end]
				}
				t.Logf("  line %d frag %d: x=%.2f w=%.2f level=%d text=%q", li, fi, fr.x, fr.w, fr.level, txt)
			}
		}
	}
	tightFr := findBox(p2, "tight").lines[0].frags[0]
	if tightFr.x < -1 {
		t.Errorf("REPRODUCED Bug 3C: #tight LTR text 'AAAA' in RTL block shifted to x=%.2f (overflowing left edge!)", tightFr.x)
	}
}

func TestReviewCT1_JustifyHangingSpace(t *testing.T) {
	// Bug 3D: text-align: justify expands ASCII space preceding trailing U+3000.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:200px;text-align:justify}
</style>
<div id=j>A B &#x3000;CCCCCCCCCCCCCCCCCCCC</div>`, 800, 600)
	b := findBox(p, "j")
	ln := b.lines[0]
	for _, fr := range ln.frags {
		s := b.ifc.para[fr.cbase:]
		for _, g := range fr.glyphs {
			if int(g.Cluster) < len(s) && s[g.Cluster] == 'B' {
				bEnd := fr.x + g.X + g.Advance
				t.Logf("'B' right edge = %.2f (want ~200.00)", bEnd)
				if bEnd < 190 {
					t.Errorf("REPRODUCED Bug 3D: justified 'B' ends at %.2f instead of 200 because trailing hanging space before U+3000 was expanded", bEnd)
				}
			}
		}
	}
}

func TestReviewCT1_PreWrapIntrinsicMismatch(t *testing.T) {
	// Bug 3E: white-space: pre-wrap max-content omits trailing U+3000,
	// even though finish() conditionally hangs it (does not hang if it fits).
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;width:max-content}
</style>
<div id=plain>AAAA</div>
<div id=ideo>AAAA&#x3000;</div>`, 800, 600)
	wPlain := p.box("plain").W()
	wIdeo := p.box("ideo").W()
	bIdeo := findBox(p, "ideo")
	t.Logf("plain W=%.2f, ideo W=%.2f, ideo line0.width=%.2f", wPlain, wIdeo, bIdeo.lines[0].width)
	if near(wIdeo, wPlain) && bIdeo.lines[0].width > wIdeo+1 {
		t.Errorf("REPRODUCED Bug 3E: pre-wrap max-content W=%.2f omits conditional trailing U+3000 (line width=%.2f overflows box)", wIdeo, bIdeo.lines[0].width)
	}
}

func TestReviewCT1_TextIndentEachLineIntrinsicMismatch(t *testing.T) {
	// Bug 5A: text-indent: each-line on anonymous block after block sibling:
	// runLines indents it, ifcMinMax does NOT!
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
.box{font:20px/20px monospace;display:inline-block}
.el{text-indent:50px each-line}
.elh{text-indent:50px each-line hanging}
</style>
<div id=ref class=box>hello</div>
<div id=el class="box el"><div>x</div>hello</div>
<div id=elwrap class="box el"><div>x</div>hello world</div>
<div id=elh class="box elh"><div>x</div>hello</div>`, 800, 600)
	wRef := p.box("ref").W()
	rEL := p.box("el")
	bEL := findBox(p, "el")
	bELWrap := findBox(p, "elwrap")
	rELH := p.box("elh")
	if rEL.W() < wRef+49 {
		t.Errorf("REPRODUCED Bug 5A (each-line): box W=%.2f < %.2f; text starts at x=%.2f and overflows box!", rEL.W(), wRef+50, bEL.Kids[1].lines[0].frags[0].x)
	}
	if len(bELWrap.Kids[1].lines) > 1 {
		t.Errorf("REPRODUCED Bug 5A (each-line wrap): inline-block wrapped 'hello world' onto %d lines!", len(bELWrap.Kids[1].lines))
	}
	if rELH.W() > wRef+1 {
		t.Errorf("REPRODUCED Bug 5A (each-line hanging): box W=%.2f > %.2f (50px extra unused width!)", rELH.W(), wRef)
	}
}

func TestReviewCT1_BidiOrderAbsInsideInlineRTL(t *testing.T) {
	// Bug 5B: bidiOrder assigns baseLevel=1 to itAbs before LTR text inside an inline span in RTL,
	// splitting [itOpen, itAbs, "abc", itClose] into ["abc", itClose, itAbs, itOpen]!
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:200px;direction:rtl}
span.bg{background:yellow}
span.pad{padding:5px;border:2px solid red;background:yellow}
.abs{position:absolute}
</style>
<div id=d1><span id=s1 class=bg><span class=abs></span>abc</span></div>
<div id=d2><span id=s2 class=pad><span class=abs></span>abc</span></div>
<div id=d3><span id=s3 class=pad>abc</span></div>`, 800, 600)

	d1Frags := findBox(p, "d1").lines[0].frags
	var boxFrag, textFrag *frag
	for _, fr := range d1Frags {
		if fr.kind == fragBox {
			boxFrag = fr
		}
		if fr.kind == fragText {
			textFrag = fr
		}
	}
	if boxFrag.w < textFrag.w-1 {
		t.Errorf("REPRODUCED Bug 5B (#d1): span background fragBox w=%.2f (x=%.2f) misses text frag w=%.2f (x=%.2f)!", boxFrag.w, boxFrag.x, textFrag.w, textFrag.x)
	}
	d2Frags := findBox(p, "d2").lines[0].frags
	boxFrag, textFrag = nil, nil
	for _, fr := range d2Frags {
		if fr.kind == fragBox {
			boxFrag = fr
		}
		if fr.kind == fragText {
			textFrag = fr
		}
	}
	if boxFrag.x > textFrag.x || boxFrag.x+boxFrag.w < textFrag.x+textFrag.w {
		t.Errorf("REPRODUCED Bug 5B (#d2): span box [%.2f, %.2f] does NOT enclose its text [%.2f, %.2f]!", boxFrag.x, boxFrag.x+boxFrag.w, textFrag.x, textFrag.x+textFrag.w)
	}
}

func TestReviewCT1_AbsStaticAfterBlockEachLine(t *testing.T) {
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
.c{position:relative;width:200px}
.el{text-indent:50px each-line}
.h{text-indent:50px hanging}
.abs{position:absolute}
</style>
<div class="c el"><div>b</div><span id=a1 class=abs>X</span><div>b2</div></div>
<div class="c h"><div>b</div><span id=a2 class=abs>X</span><div>b2</div></div>`, 800, 600)
	t.Logf("a1 (each-line after block): X=%.2f (want 50)", p.box("a1").Min.X)
	t.Logf("a2 (hanging after block): X=%.2f (want 50)", p.box("a2").Min.X)
}

func TestReviewCT1_FieldWrapKeepHangul(t *testing.T) {
	cs := css.InitialStyle()
	cs.TextWrapMode = css.TextWrapModeWrap
	cs.WordBreak = css.WordBreakKeepHangul
	fw := FieldWrapOf(cs)
	if fw.WordBreak != text.WordBreakKeepHangul {
		t.Errorf("REPRODUCED Bug 1A: FieldWrapOf(keep-hangul).WordBreak = %v, want %v", fw.WordBreak, text.WordBreakKeepHangul)
	}
}

func TestReviewCT1_KeepHangulCompatJamo(t *testing.T) {
	// Check Hangul Compatibility Jamo (U+3131..U+318E) under keep-hangul vs keep-all
	s := "ㅋㅋㅋ ㅎㅎㅎ"
	ka := text.LineBreaks(s, text.LineBreakOptions{WordBreak: text.WordBreakKeepAll})
	kh := text.LineBreaks(s, text.LineBreakOptions{WordBreak: text.WordBreakKeepHangul})
	t.Logf("keep-all breaks on %q: %+v", s, ka)
	t.Logf("keep-hangul breaks on %q: %+v", s, kh)
}

// A long lang attribute costs nothing more: only its primary subtag
// is read (it was parsed whole for every transformed text node).
func TestReviewCT1_HostileLangScaling(t *testing.T) {
	d := dom.NewDocument()
	root := d.CreateElement("html")
	root.SetAttribute("lang", "tr-u"+strings.Repeat("-aa-bbbb", 5000)) // 40 KB
	cur := root
	for i := 0; i < 30; i++ {
		el := d.CreateElement("div")
		cur.AppendChild(el)
		cur = el
	}
	if got := changeCase("istanbul", true, cur); got != "İSTANBUL" {
		t.Errorf("changeCase under a long Turkish tag = %q", got)
	}
	allocs := testing.AllocsPerRun(50, func() { _ = changeCase("istanbul", true, cur) })
	if allocs > 40 {
		t.Errorf("changeCase allocates %v times per call under a 40 KB lang", allocs)
	}
	for in, want := range map[string]string{"tr-TR": "tr", "EN": "en", "x": "", "toolongtag-x": "", "e1": "", "": "", "tr-Cyrl": "", "tr-Latn-TR": "tr", "el-Grek": "el", "el-Latn": ""} {
		if got := primaryLang(in); got != want {
			t.Errorf("primaryLang(%q) = %q, want %q", in, got, want)
		}
	}
}
