package proto

import "browser/tabproc/wire"

// Restore is a tab's session history the browser restores (session
// restore, reopening a closed tab, crash recovery): the entries, oldest
// first, and the current one, whose load goes with Token (the browser's
// navigation for that URL, as Navigate). The other entries are what back
// and forward offer; their loads go as history steps (broker: with the
// current document's authority).
type Restore struct {
	Entries          []RestoreEntry
	Current          int
	Token            uint64
	ScrollX, ScrollY float64
}

// RestoreEntry is one history entry.
type RestoreEntry struct {
	URL, Title string
	Post       bool // the entry's document is the result of a POST
}

// limits of a restore: as the engine's history (nav.go maxHistEntries)
const (
	maxRestoreEntries = 200
	maxRestoreTitle   = 1 << 10
)

// Encode encodes r, leaving out the entries farthest from the current
// one until it fits a message; nil if even the current one alone does not.
// An entry whose URL is longer than the protocol carries is left out as
// well: the engine accepts longer URLs than a message can hold, and a
// history published without such an entry is better than a tab failed
// for an honest report. nil when that is the current entry.
func (r Restore) Encode() []byte {
	es, cur := r.Entries, r.Current
	if cur < 0 || cur >= len(es) || len(es[cur].URL) > maxURL {
		return nil
	}
	fits := make([]RestoreEntry, 0, len(es))
	for i, e := range es {
		if len(e.URL) > maxURL {
			if i < cur {
				cur--
			}
			continue
		}
		fits = append(fits, e)
	}
	es = fits
	if len(es) > maxRestoreEntries {
		lo := min(max(0, cur-maxRestoreEntries/2), len(es)-maxRestoreEntries)
		es, cur = es[lo:lo+maxRestoreEntries], cur-lo
	}
	for {
		var w wire.Writer
		w.U32(uint32(len(es)))
		for _, e := range es {
			w.Str(e.URL)
			w.Str(clip(e.Title, maxRestoreTitle))
			w.Bool(e.Post)
		}
		w.U32(uint32(cur))
		w.U64(r.Token)
		w.F64(r.ScrollX)
		w.F64(r.ScrollY)
		if b := w.Out(); b != nil {
			return b
		}
		if len(es) == 1 {
			return nil
		}
		// drop the entry farthest from the current one
		if cur > len(es)-1-cur {
			es, cur = es[1:], cur-1
		} else {
			es = es[:len(es)-1]
		}
	}
}

// DecodeRestore decodes a Restore.
func DecodeRestore(b []byte) (Restore, error) {
	rd := wire.NewReader(b)
	n := int(rd.U32())
	if n < 1 || n > maxRestoreEntries {
		return Restore{}, ErrBad
	}
	r := Restore{Entries: make([]RestoreEntry, 0, n)}
	for range n {
		r.Entries = append(r.Entries, RestoreEntry{URL: rd.Str(maxURL), Title: rd.Str(maxRestoreTitle), Post: rd.Bool()})
	}
	r.Current = int(rd.U32())
	r.Token = rd.U64()
	r.ScrollX, r.ScrollY = rd.F64(), rd.F64()
	if rd.Done() != nil || r.Current < 0 || r.Current >= n {
		return Restore{}, ErrBad
	}
	return r, nil
}
