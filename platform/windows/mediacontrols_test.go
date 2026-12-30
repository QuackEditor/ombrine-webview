package windows

import (
	"strings"
	"testing"

	"browser/platform/osmedia"
)

func TestSMTCMapping(t *testing.T) {
	s := osmedia.Session{State: "playing", Actions: []string{"play", "pause", "nexttrack"}}
	for button, want := range map[int32]string{0: "play", 1: "pause", 2: "pause", 6: "nexttrack", 7: "", 3: "", 4: "", 99: "", -1: ""} {
		if got := smtcAction(button, s); got != want {
			t.Errorf("button %d: %q, want %q", button, got, want)
		}
	}
	if got := smtcAction(2, osmedia.Session{Actions: []string{"stop", "pause"}}); got != "stop" {
		t.Errorf("stop: %q", got)
	}
	en := smtcEnabled(s)
	if !en[vtSMTCPutIsPlayEnabled] || !en[vtSMTCPutIsNextEnabled] || en[vtSMTCPutIsPrevEnabled] || en[vtSMTCPutIsStopEnabled] {
		t.Errorf("enabled %v", en)
	}
	if smtcStatus(s) != smtcStatusPlaying || smtcStatus(osmedia.Session{State: "paused"}) != smtcStatusPaused ||
		smtcStatus(osmedia.Session{State: "none"}) != smtcStatusClosed {
		t.Error("status")
	}
	if got := smtcText("a\x00b\xff" + strings.Repeat("é", 1000)); strings.ContainsRune(got, 0) || len(got) > 1024 || !strings.HasPrefix(got, "ab\uFFFD") {
		t.Errorf("text %q", got[:10])
	}
}
