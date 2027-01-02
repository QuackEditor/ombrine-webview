package engine

import (
	"testing"

	"browser/media/mstream"
	"browser/rtc/pc"
)

func TestReviewRemoteHardwarePolicyIgnoresRTC(t *testing.T) {
	noHWVEnv(t)
	fakeRegistry(t)
	// As tabproc/tab/files.go prepare does for a media-capable tab.
	oldMode := HWVideoModeOf(nil)
	t.Cleanup(func() { SetHWVideoMode(nil, oldMode) })
	SetHWVideoMode(nil, HWVideoAll)
	pages := map[string]string{"/": `<!doctype html><p>x`}
	s := newServer(t, pages)
	tp := newWebPage(t, func(c *Config) {
		c.RemoteHardwarePolicy = func(uint64) (bool, bool, bool) { return false, false, false }
	})
	tp.load(s.URL + "/")
	var h264, noPlat, allowed bool
	tp.do(func(d *Doc) {
		probe, np := d.ds.hwvRTCProbe()
		env := &pc.Env{Codecs: probe, NoPlatformVideo: np}
		h264, _ = hasH264(env.Capabilities(mstream.Video, false))
		noPlat = np()
		allowed = webHost{&host{d.ds}}.HardwareVideoAllowed()
	})
	t.Logf("allowed=%v h264=%v noPlat=%v", allowed, h264, noPlat)
	if allowed || !noPlat || h264 {
		t.Fatalf("disallowed doc policy mismatch: allowed=%v H264 offered=%v noPlat=%v", allowed, h264, noPlat)
	}
}
