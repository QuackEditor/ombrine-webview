package ui

import (
	"image"
	"testing"

	"browser/engine"
)

// A tab process's audible reports reach the UI only from the current
// process, once per change; a crash or a new process ends the speaker
// icon an earlier one turned on.
func TestRemotePageAudible(t *testing.T) {
	var got []bool
	p := &remotePage{cfg: engine.Config{OnAudible: func(on bool) { got = append(got, on) }}}
	p.tabGen, p.startGen = 1, 2
	p.audible(1, true) // an earlier process
	p.audible(2, true) // the one starting: its sound plays already
	p.tabGen = 2
	p.audible(2, true)
	p.audibleReset() // crash
	p.audibleReset()
	p.audible(2, false)
	p.audible(2, true)
	p.crashed = image.NewRGBA(image.Rect(0, 0, 1, 1))
	p.audibleReset()
	p.audible(2, true) // crashed: a late report
	p.crashed = nil
	p.audible(2, true)
	p.closed = true
	p.audible(2, false) // closed: the tab is gone
	want := []bool{true, false, true, false, true}
	if len(got) != len(want) {
		t.Fatalf("reports %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("reports %v, want %v", got, want)
		}
	}
	if p.SetAudioMuted(true); !p.AudioMuted() {
		t.Fatal("mute not kept without a tab process")
	}
}
