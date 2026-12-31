package layout

// CSS Text 4 §5.4 leaves the choice of breaks to the UA. Follow Blink's
// text-wrap: pretty heuristic: reconsider the last four lines when a
// single unbreakable piece takes up less than a third of the last line.
// Hold back only those lines, before trimming, justification and bidi
// reordering. Earlier lines go through finish as usual.
const (
	prettyLines     = 4
	prettyMinPieces = 4   // three soft breaks, as in Blink
	prettyMaxParts  = 128 // bound the quadratic search even with break-all
)

type prettyWrap struct {
	lines [prettyLines]prettyLine
	n     int
}

type prettyLine struct {
	parts            []part
	cuts             []prettyCut
	left, ind, avail float64
	skip             bool
}

type prettyCut struct {
	end            int     // index after the last part
	advance, width float64 // cumulative, including and excluding trailing spaces
}

func (p *prettyWrap) segment(end int, advance, trail float64, ok bool) {
	ln := &p.lines[p.n]
	// Never move an emergency break, or split off spaces or empty boxes.
	if !ok || end > prettyMaxParts || advance <= trail {
		ln.skip = true
		return
	}
	ln.cuts = append(ln.cuts, prettyCut{end, advance, advance - trail})
}

func (p *prettyWrap) line(lb *lineBreaker, parts []part, left, ind, avail float64, last, content bool) {
	ln := &p.lines[p.n]
	ln.parts, ln.left, ln.ind, ln.avail = parts, left, ind, avail
	// A content line is at least as tall as the root strut. If a float
	// might still affect the next line, we need this line's actual height.
	if len(lb.deferred) != 0 || p.n == 0 && len(lb.f.floats) != 0 &&
		(lb.firstStyle != nil || lb.f.hasFloatsBelow(lb.by+lb.cy+lb.y+lb.strutH)) {
		ln.skip = true
	}
	p.n++
	if c := lb.l.clamp; c != nil && (c.left < p.n || c.left == p.n && !last) {
		ln.skip = true // don't move hidden content across the clamp
	}
	if last || ln.skip || !content {
		if last && p.n > 1 && !ln.skip && len(ln.cuts) == 1 && ln.cuts[0].width < avail/3 {
			p.optimize(lb)
		}
		for i := range p.n {
			l := &p.lines[i]
			lb.finish(l.parts, l.left, l.ind, l.avail, last && i == p.n-1, content || i < p.n-1)
			*l = prettyLine{cuts: l.cuts[:0]}
		}
		p.n = 0
	} else if p.n == prettyLines {
		// The paragraph continues, so the oldest line is settled.
		first := p.lines[0]
		lb.finish(first.parts, first.left, first.ind, first.avail, false, true)
		copy(p.lines[:], p.lines[1:])
		p.n--
		p.lines[p.n] = prettyLine{cuts: first.cuts[:0]}
	}
}

// optimize finds the least ragged set of breaks with the greedy line
// count. A cut records both the width if we break there and the advance
// to the start of the next piece, so spaces count only inside a line.
func (p *prettyWrap) optimize(lb *lineBreaker) {
	var cuts [prettyMaxParts + 1]prettyCut
	n, end, advance := 0, 0, 0.0
	for _, ln := range p.lines[:p.n] {
		if end+len(ln.parts) > prettyMaxParts {
			return
		}
		for _, c := range ln.cuts {
			n++
			cuts[n] = prettyCut{end + c.end, advance + c.advance, advance + c.width}
		}
		end += len(ln.parts)
		advance = cuts[n].advance
	}
	if n < prettyMinPieces {
		return
	}

	// For each possible line end, keep the cheapest path to it. Prefer
	// fewer lines, then minimize squared unused space on non-final lines.
	// Blink's last-word penalty (10,000 plus four times that on the
	// last line) favors moving a word unless it leaves a very large gap.
	type path struct {
		lines, prev int
		cost        float64
	}
	var best [prettyMaxParts + 1]path
	for j := 1; j <= n; j++ {
		lb.l.t.tickN(j)
		best[j] = path{lines: p.n + 1}
		for i := 0; i < j; i++ {
			from := best[i]
			if from.lines >= p.n || from.lines+1 > best[j].lines {
				continue
			}
			slack := p.lines[from.lines].avail - (cuts[j].width - cuts[i].advance)
			if slack < -eps {
				continue
			}
			cost := from.cost
			if j != n {
				cost += slack * slack
			} else if i == n-1 {
				cost += 50000
			}
			if from.lines+1 < best[j].lines || cost < best[j].cost {
				best[j] = path{from.lines + 1, i, cost}
			}
		}
	}
	if best[n].lines != p.n {
		return
	}

	parts := make([]part, 0, end)
	for _, ln := range p.lines[:p.n] {
		parts = append(parts, ln.parts...)
	}
	for i := p.n - 1; i >= 0; i-- {
		prev := best[n].prev
		p.lines[i].parts = parts[cuts[prev].end:cuts[n].end]
		n = prev
	}
}
