package host

import "testing"

// TestPlainFileName: a resource name from the tab can only be a plain
// file name inside the companion folder.
func TestPlainFileName(t *testing.T) {
	for _, ok := range []string{"a.png", "style-v2.css", "x y.png", "a.b.c"} {
		if !plainFileName(ok) {
			t.Errorf("%q: rejected", ok)
		}
	}
	for _, bad := range []string{"", ".bashrc", ".", "..", "../x", "..\\x", "a/b", "a\\b", "/x", "C:x", "a:b", "x/"} {
		if plainFileName(bad) {
			t.Errorf("%q: accepted", bad)
		}
	}
	if plainFileName(string(make([]byte, 256))) {
		t.Error("256-byte name accepted")
	}
}
