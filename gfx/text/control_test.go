package text

import "testing"

// Control characters are drawn (CSS Text 3 §4.1), except tab, the
// segment breaks and form feed, which white-space processing handles.
func TestVisibleControl(t *testing.T) {
	for _, c := range []struct {
		in   rune
		want rune
		ok   bool
	}{
		{'\t', 0, false}, {'\n', 0, false}, {'\r', 0, false}, {'\f', 0, false},
		{0x01, 0x2401, true}, {0x1B, 0x241B, true}, {0x7F, 0x2421, true},
		{0x85, 0xFFFD, true}, {0x9F, 0xFFFD, true}, {'a', 'a', true},
	} {
		if r, ok := visibleControl(c.in); r != c.want || ok != c.ok {
			t.Errorf("visibleControl(%U) = %U, %v; want %U, %v", c.in, r, ok, c.want, c.ok)
		}
	}
}
