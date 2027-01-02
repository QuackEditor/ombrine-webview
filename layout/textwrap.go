package layout

import (
	"browser/css"
)

// text-wrap-style: balance (CSS Text 4 §5.1); pretty is in
// inline_pretty.go.
//
// Blocks of at most balanceMaxLines lines are laid out again with every
// line after the first segment of a line narrowed by a constant amount
// (lineBreaker.narrow), as Blink does, so floats and text-indent keep
// their shape. The largest narrowing that keeps the line count evens
// out the line lengths. The line box keeps its full width: text-align
// and justification use the space the line really has. The search is a
// bisection of at most balanceSteps layouts of the block's lines.
// Not inside a -webkit-line-clamp container.

const (
	balanceMaxLines  = 10  // Firefox's limit; Blink uses 6
	balanceSteps     = 10  // layouts per bisection
	balancePrecision = 0.5 // px
)

// wrapStyle applies text-wrap-style: balance to lb, the greedy layout of
// root's lines, and returns the layout to keep. nfl is the float count
// of f before root's lines were laid out.
func (l *lctx) wrapStyle(root *Box, f *bfc, bx, by, cbH float64, nfl int, lb *lineBreaker) *lineBreaker {
	cs := root.Style
	if cs == nil || cs.TextWrapMode != css.TextWrapModeWrap || cs.TextWrapStyle != css.TextWrapStyleBalance {
		return lb
	}
	n := len(lb.lines)
	if n < 2 || n > balanceMaxLines || lb.cw <= 0 || l.clamp != nil {
		// (inside -webkit-line-clamp, Blink balances only the lines
		// shown; keep the greedy breaks there)
		return lb
	}
	for i := range lb.d.items {
		if lb.d.items[i].kind == itBlock {
			return lb // block-in-inline splits the paragraph
		}
	}
	cur := lb // the layout whose boxes are positioned
	run := func(delta float64) *lineBreaker {
		f.truncate(nfl)
		r := l.newLineBreaker(root, f, bx, by, cbH)
		r.narrow = delta
		r.run(l.prepareLines(r))
		cur = r
		return r
	}
	// the largest narrowing that keeps n lines
	best, bestD := lb, 0.0
	lo, hi := 0.0, lb.cw
	for k := 0; k < balanceSteps && hi-lo > balancePrecision; k++ {
		mid := (lo + hi) / 2
		if r := run(mid); len(r.lines) == n {
			lo, best, bestD = mid, r, mid
		} else {
			hi = mid
		}
	}
	if cur != best {
		return run(bestD)
	}
	return best
}
