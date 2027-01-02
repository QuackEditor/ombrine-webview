package idb

// BudgetCodec creates an extractor with one conversion budget shared across all
// indexes of a request. reserve must be called before allocating copied keys.
// A budget failure must return QuotaExceededError, never a partial set of keys.
type BudgetCodec interface {
	NewKeyExtractor(reserve func(int) bool) func([]byte, KeyPath, bool) ([]Key, error)
}

// EncodedLen returns the exact size without allocating an encoded key.
func (k Key) EncodedLen() int {
	switch k.Type {
	case KeyNumber, KeyDate:
		return 9
	case KeyString:
		n := 3
		for _, u := range k.Str {
			n += 2
			if byte(u>>8) == 0 {
				n++
			}
			if byte(u) == 0 {
				n++
			}
		}
		return n
	case KeyBinary:
		n := 3
		for _, b := range k.Bin {
			n++
			if b == 0 {
				n++
			}
		}
		return n
	case KeyArray:
		n := 2
		for _, e := range k.Arr {
			n += e.EncodedLen()
		}
		return n
	}
	return 0
}
