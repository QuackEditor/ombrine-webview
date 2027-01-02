package host

import (
	"testing"

	"browser/engine"
)

// A tab repeating reload notices costs the browser at most a few a
// second.
func TestReloadNoticePaced(t *testing.T) {
	got := 0
	tab := &Tab{o: Options{OnReloadNotice: func(engine.ReloadNotice) { got++ }}}
	for i := 0; i < 1000; i++ {
		tab.reloadNotice(engine.ReloadNotice{Reason: engine.ReloadReasonJS, Needed: i%2 == 0})
	}
	if got != 1 {
		t.Fatalf("%d notices passed", got)
	}
}
