package layout

// Regression tests from the review of the #27 merge (rev-pr27).

import (
	"fmt"
	"strings"
	"testing"
)

func TestReviewPR27_TabOverTrim(t *testing.T) {
	// Bug 1a: trimHang subtracts it.textWidth(p.to-1, p.to) instead of the
	// actual tab advance from measure()/tabWidths. When actual tab width >
	// it.textWidth('\t') (e.g. positive letter-spacing, or a tab that skips a
	// near tab stop), trimHang over-spends excess and deletes spaces before
	// the tab that actually fit on the line.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;letter-spacing:50px;white-space:pre-wrap;text-align:right;width:200px}
</style>
<div id=want>ab </div>
<div id=tab>ab &#9;</div>`, 800, 600)
	want := textFrags(p, "want")
	got := textFrags(p, "tab")
	if len(want) != 1 || len(got) != 1 {
		t.Fatalf("frags: want=%d got=%d", len(want), len(got))
	}
	w, g := want[0], got[0]
	t.Logf("want: x=%.2f w=%.2f text=%q", w.x, w.w, findBox(p, "want").ifc.para[w.start:w.end])
	t.Logf("got:  x=%.2f w=%.2f text=%q", g.x, g.w, findBox(p, "tab").ifc.para[g.start:g.end])
	if !near(g.w, w.w) || !near(g.x, w.x) {
		t.Errorf("REPRODUCED Bug 1a (tab over-trim): got x=%.2f w=%.2f (%q), want x=%.2f w=%.2f (%q)",
			g.x, g.w, findBox(p, "tab").ifc.para[g.start:g.end],
			w.x, w.w, findBox(p, "want").ifc.para[w.start:w.end])
	}
}

func TestReviewPR27_TabOverTrimNoLetterSpacing(t *testing.T) {
	// Even with letter-spacing: 0, when cur is within space/2 of a tab stop,
	// tabWidths skips the near stop so tw > T = it.textWidth('\t').
	p0 := layoutHTML(t, `<!doctype html><style>body{margin:0}div{font:20px/20px monospace;width:max-content}</style><div id=c>a</div>`, 800, 600)
	ch := p0.box("c").W()
	pad := ch - 2
	avail := 8*ch + 1
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;text-align:right;width:%.2fpx}
span{padding-left:%.2fpx}
</style>
<div id=want><span>aaaaaa </span></div>
<div id=tab><span>aaaaaa &#9;</span></div>`, avail, pad)
	p := layoutHTML(t, html, 800, 600)
	want := textFrags(p, "want")[0]
	got := textFrags(p, "tab")[0]
	t.Logf("ch=%.2f avail=%.2f want=%q (w=%.2f) got=%q (w=%.2f)",
		ch, avail,
		findBox(p, "want").ifc.para[want.start:want.end], want.w,
		findBox(p, "tab").ifc.para[got.start:got.end], got.w)
	if !near(got.w, want.w) {
		t.Errorf("REPRODUCED Bug 1a (no letter-spacing): got %q w=%.2f, want %q w=%.2f",
			findBox(p, "tab").ifc.para[got.start:got.end], got.w,
			findBox(p, "want").ifc.para[want.start:want.end], want.w)
	}
}

func TestReviewPR27_TabUnderTrimExhaustsLoop(t *testing.T) {
	// Bug 1b: When actual tab advance < it.textWidth('\t'), each trimmed tab
	// over-deducts excess in trimHang, exhausting the n < 2 rerun loop and
	// leaving overflowing preserved tabs on the line (spurious ellipsis +
	// overflowing line width).
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;width:900px;overflow:hidden;text-overflow:ellipsis;text-align:right}
</style>
<div id=d><span style="letter-spacing:100px">a&#9;</span><span style="letter-spacing:-11px">&#9;&#9;&#9;</span></div>`, 1200, 600)
	b := findBox(p, "d")
	ln := b.lines[0]
	hasEll := lineHasEllipsis(ln)
	t.Logf("lines=%d line0.width=%.2f avail=900 hasEllipsis=%v", len(b.lines), ln.width, hasEll)
	for fi, fr := range ln.frags {
		txt := ""
		if fr.kind == fragText {
			if fr.gen != "" {
				txt = "GEN:" + fr.gen
			} else {
				txt = b.ifc.para[fr.start:fr.end]
			}
		}
		t.Logf("  frag %d: kind=%d x=%.2f w=%.2f text=%q", fi, fr.kind, fr.x, fr.w, txt)
	}
	if hasEll || ln.width > 901 {
		t.Errorf("REPRODUCED Bug 1b (tab under-trim exhausts n<2): line0.width=%.2f > avail=900, hasEllipsis=%v", ln.width, hasEll)
	}
}

func TestReviewPR27_OghamAndCollapsibleExcessBudget(t *testing.T) {
	// Bug 2: In trimHang, collapsible ogham (U+1680) and collapsible spaces
	// are gated by `excess > eps` and charge `excess`. When preserved spaces
	// after a normal span consume excess, the now-trailing collapsible ogham
	// or collapsible space in the normal span is NOT removed!
	p0 := layoutHTML(t, `<!doctype html><style>body{margin:0}div{font:20px/20px monospace;width:max-content}</style><div id=a>aaaa</div>`, 800, 600)
	w4 := p0.box("a").W()
	avail := w4 + 14
	html := fmt.Sprintf(`<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;width:%.2fpx;text-align:right}
.n{white-space:normal;background:yellow}
</style>
<div id=ogham><span class=n>aaaa&#x1680;</span>   </div>
<div id=ogham2><span class=n>aaaa&#x1680;&#x1680;</span>   </div>
<div id=sp><span class=n>aaaa </span>   </div>
<div id=sandwich style="width:%.2fpx">aaaa  <span class=n>&#x1680;</span>   </div>`, avail, w4+35)
	p := layoutHTML(t, html, 800, 600)
	for _, id := range []string{"ogham", "ogham2", "sp", "sandwich"} {
		b := findBox(p, id)
		ln := b.lines[0]
		t.Logf("#%s: line0.width=%.2f", id, ln.width)
		for fi, fr := range ln.frags {
			txt := ""
			if fr.kind == fragText {
				txt = b.ifc.para[fr.start:fr.end]
			}
			t.Logf("  frag %d: kind=%d x=%.2f w=%.2f text=%q", fi, fr.kind, fr.x, fr.w, txt)
			if fr.kind == fragText && (strings.HasSuffix(txt, "\u1680") || (id == "sp" && strings.HasSuffix(txt, " "))) {
				t.Errorf("REPRODUCED Bug 2 (#%s): collapsible trailing %q was NOT trimmed (drawn at x=%.2f..%.2f)!", id, txt, fr.x, fr.x+fr.w)
			}
		}
	}
}

func TestReviewPR27_Step2cConditionalMixedSpans(t *testing.T) {
	// Bug 3: Step 2c overwrites `conditional` across parts, even on parts
	// with no hanging spaces (q == p.to), and mixes conditional/unconditional
	// spans into one boolean.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;width:150px;text-align:right}
</style>
<div id=ref>AAAA</div>
<div id=wbr>AAAA<wbr>&#x3000;</div>
<div id=pw_before><span style="white-space:pre-wrap">AAAA</span>&#x3000;</div>
<div id=mix_pw_after style="white-space:pre-wrap"><span style="white-space:normal">AAAA&#x3000;</span>  </div>`, 800, 600)

	refFr := textFrags(p, "ref")[0]
	for _, id := range []string{"wbr", "pw_before"} {
		fr := textFrags(p, id)[0]
		t.Logf("#%s: first frag x=%.2f w=%.2f text=%q (want x=%.2f)", id, fr.x, fr.w, findBox(p, id).ifc.para[fr.start:fr.end], refFr.x)
		if !near(fr.x, refFr.x) {
			t.Errorf("REPRODUCED Bug 3a (#%s): normal U+3000 failed to hang! 'AAAA' at x=%.2f, want %.2f", id, fr.x, refFr.x)
		}
	}

	bMix := findBox(p, "mix_pw_after")
	ln := bMix.lines[0]
	maxRight := 0.0
	for fi, fr := range ln.frags {
		if fr.kind == fragText {
			txt := bMix.ifc.para[fr.start:fr.end]
			t.Logf("#mix_pw_after frag %d: x=%.2f..%.2f text=%q", fi, fr.x, fr.x+fr.w, txt)
			if fr.x+fr.w > maxRight {
				maxRight = fr.x + fr.w
			}
		}
	}
	if maxRight > 151 {
		t.Errorf("REPRODUCED Bug 3b (#mix_pw_after): fitting pre-wrap spaces hung past 150px box to %.2f!", maxRight)
	}
}

func TestReviewPR27_TrailingHangableNewlineAndTab(t *testing.T) {
	// Bug 4: trailingHangable stops at '\n' and '\t'
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace}
.mn{width:min-content}
.mx{width:max-content}
</style>
<div id=bare class=mx>ab</div>
<div id=pw_mn_end class=mn style="white-space:pre-wrap">ab   </div>
<div id=pw_mn_nl class=mn style="white-space:pre-wrap">ab   &#10;c</div>
<div id=pl_mx_ideo class=mx style="white-space:pre-line">ab&#x3000;</div>
<div id=pl_mx_ideo_nl class=mx style="white-space:pre-line">ab&#x3000;&#10;c</div>
<div id=pl_mx_ogham_nl class=mx style="white-space:pre-line">ab&#x1680;&#10;c</div>
<div id=pw_tab_ideo style="white-space:pre-wrap;width:50px;overflow:hidden;text-overflow:ellipsis">ab&#9;&#x3000;</div>`, 800, 600)

	bare := p.box("bare").W()
	if !near(p.box("pw_mn_nl").W(), bare) {
		t.Errorf("REPRODUCED Bug 4a: pre-wrap min-content of 'ab   \\nc' = %.2f, want %.2f", p.box("pw_mn_nl").W(), bare)
	}
	if !near(p.box("pl_mx_ideo_nl").W(), bare) {
		t.Errorf("REPRODUCED Bug 4b (U+3000): pre-line max-content of 'ab\\u3000\\nc' = %.2f, want %.2f", p.box("pl_mx_ideo_nl").W(), bare)
	}
	if !near(p.box("pl_mx_ogham_nl").W(), bare) {
		t.Errorf("REPRODUCED Bug 4b (U+1680): pre-line max-content of 'ab\\u1680\\nc' = %.2f, want %.2f", p.box("pl_mx_ogham_nl").W(), bare)
	}
	bTabIdeo := findBox(p, "pw_tab_ideo")
	if lineHasEllipsis(bTabIdeo.lines[0]) {
		t.Errorf("REPRODUCED Bug 4c: pre-wrap 'ab\\t\\u3000' spuriously ellipsized (line0.width=%.2f, avail=50)", bTabIdeo.lines[0].width)
	}
}

func TestReviewPR27_SplitLigaturesIgnorableAfterNewline(t *testing.T) {
	// Bug 5: splitLigatures only strips trailing '\n' at s[end-1]; if a
	// default-ignorable (e.g. ZWSP, U+2028 line separator, BOM, LRM, SHY)
	// follows '\n', s[end-1] != '\n' so '\n' and the ignorable still steal
	// 2/3 of the preceding character's advance.
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;text-align:right;width:200px}
</style>
<div id=want>ab</div>
<div id=nl_zwsp>ab&#10;&#x200b;x</div>
<div id=nl_lsep>ab&#10;&#x2028;x</div>
<div id=nl_bom>ab&#10;&#xfeff;x</div>
<div id=nl_shy>ab&#10;&#xad;x</div>`, 800, 600)

	w := textFrags(p, "want")[0]
	for _, id := range []string{"nl_zwsp", "nl_lsep", "nl_bom", "nl_shy"} {
		g := textFrags(p, id)[0]
		t.Logf("#%s: got x=%.2f w=%.2f, want x=%.2f w=%.2f", id, g.x, g.w, w.x, w.w)
		if !near(g.x, w.x) || !near(g.w, w.w) {
			t.Errorf("REPRODUCED Bug 5 (#%s): got x=%.2f w=%.2f, want x=%.2f w=%.2f", id, g.x, g.w, w.x, w.w)
		}
	}
}

func TestReviewPR27_RTLPreWrapAndHostileInputs(t *testing.T) {
	// Smoke-test RTL pre-wrap alignment, justification, ellipsis, and hostile inputs
	// (huge space runs, negative/huge spacing, huge tab-size, zero/negative width).
	p := layoutHTML(t, `<!doctype html><style>
body{margin:0}
div{font:20px/20px monospace;white-space:pre-wrap;direction:rtl;width:74px}
.ell{overflow:hidden;text-overflow:ellipsis}
</style>
<div id=rtl_fit>&#x05D0;&#x05D1;  </div>
<div id=rtl_over class=ell>&#x05D0;&#x05D1;&#x05D2;&#x05D3;          </div>
<div id=rtl_ideo class=ell>&#x05D0;&#x05D1;&#x05D2;&#x05D3;&#x3000;</div>
<div id=rtl_just style="text-align-last:justify;width:150px">&#x05D0; &#x05D1;  </div>
<div id=huge_sp style="width:60px;direction:ltr">ab`+strings.Repeat(" ", 100000)+`</div>
<div id=neg_ws style="width:60px;direction:ltr;word-spacing:-1000px">ab     </div>
<div id=huge_ls style="width:60px;direction:ltr;letter-spacing:1e9px">ab     </div>
<div id=huge_ts style="width:60px;direction:ltr;tab-size:1e9">ab&#9;&#9;&#9;</div>
<div id=zero_w style="width:0;direction:ltr">ab     </div>`, 800, 600)

	if lineHasEllipsis(findBox(p, "rtl_over").lines[0]) {
		t.Errorf("rtl_over spuriously ellipsized")
	}
	if lineHasEllipsis(findBox(p, "rtl_ideo").lines[0]) {
		t.Errorf("rtl_ideo spuriously ellipsized")
	}
	t.Logf("huge_sp lines=%d line0.w=%.2f", len(findBox(p, "huge_sp").lines), findBox(p, "huge_sp").lines[0].width)
	t.Logf("neg_ws lines=%d line0.w=%.2f", len(findBox(p, "neg_ws").lines), findBox(p, "neg_ws").lines[0].width)
	t.Logf("huge_ls lines=%d line0.w=%.2f", len(findBox(p, "huge_ls").lines), findBox(p, "huge_ls").lines[0].width)
	t.Logf("huge_ts lines=%d line0.w=%.2f", len(findBox(p, "huge_ts").lines), findBox(p, "huge_ts").lines[0].width)
	t.Logf("zero_w lines=%d line0.w=%.2f", len(findBox(p, "zero_w").lines), findBox(p, "zero_w").lines[0].width)
}
