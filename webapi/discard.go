package webapi

import (
	"strings"

	"browser/js"
)

// DiscardHistory copies only small data trees. A structured clone can also
// contain host objects, huge sparse arrays, shared references and cycles.
func (w *Window) DiscardHistory() any {
	root, _ := w.historyState.(*sval)
	seen := make(map[*sval]bool)
	nodes, left := 256, 16<<10
	var copyValue func(*sval, int) *sval
	copyValue = func(s *sval, depth int) *sval {
		if s == nil || depth > 16 || nodes == 0 || len(s.s) > left {
			return nil
		}
		nodes--
		left -= len(s.s)
		out := &sval{kind: s.kind}
		switch s.kind {
		case svUndefined, svNull, svBool, svNumber, svString:
			out.b, out.f, out.s = s.b, s.f, strings.Clone(s.s)
		case svArray, svObject:
			if seen[s] {
				return nil
			}
			seen[s] = true
			if len(s.keys) != len(s.vals) || len(s.keys) > nodes || s.length < 0 || s.length > 256 {
				return nil
			}
			out.length = s.length
			for i, key := range s.keys {
				if len(key) > left {
					return nil
				}
				left -= len(key)
				v := copyValue(s.vals[i], depth+1)
				if v == nil {
					return nil
				}
				out.keys = append(out.keys, strings.Clone(key))
				out.vals = append(out.vals, v)
			}
		default:
			return nil
		}
		return out
	}
	if s := copyValue(root, 0); s != nil {
		return s
	}
	return nil
}

// RestoreDiscardHistory seeds the new realm before its first script.
func (w *Window) RestoreDiscardHistory(state any) {
	w.historyState = state
	w.historyStateJS = js.Undefined
}
