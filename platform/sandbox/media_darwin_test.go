//go:build darwin && !ios && !nogpu

package sandbox

import (
	"strings"
	"testing"
)

func TestMediaServicesScoped(t *testing.T) {
	if len(lockSteps(ReadFonts)) != 0 {
		t.Fatal("strict process has services")
	}
	rules := strings.Join(lockSteps(VideoDecode|VideoEncode), "\n")
	for _, s := range []string{"com.apple.coremedia.videodecoder", "com.apple.coremedia.videoencoder"} {
		if !strings.Contains(rules, s) {
			t.Fatal(s)
		}
	}
}
