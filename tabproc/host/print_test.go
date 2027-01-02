package host

import (
	"errors"
	"testing"

	"browser/engine"
)

// TestPrintErrKeepsSentinels: both of the engine's print sentinels cross
// the wire as text and come back as themselves.
func TestPrintErrKeepsSentinels(t *testing.T) {
	for _, s := range []error{engine.ErrPrintDocumentChanged, engine.ErrPrintPreviewStale} {
		if got := printErr(errors.New(s.Error())); got != s {
			t.Errorf("%v came back as %v", s, got)
		}
	}
	other := errors.New("print failed")
	if got := printErr(other); got != other {
		t.Errorf("another error came back as %v", got)
	}
	if printErr(nil) != nil {
		t.Error("nil error changed")
	}
}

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
