package engine

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"browser/media/mediatest"
	"browser/netload"
)

// Every request is answered in memory: this test never contacts YouTube.
type youtubePlaybackTransport struct{ page string }

func (tr youtubePlaybackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html"}},
		Body: io.NopCloser(strings.NewReader(tr.page)), Request: req}, nil
}

func TestYouTubeBackgroundPagePlayback(t *testing.T) {
	mediatest.Register()
	file := mediatest.File(mediatest.Spec{Video: true, Audio: true, W: 16, H: 8, FPS: 5, Duration: 5 * time.Second})
	page := `<!doctype html><video id=v controls preload=auto src="data:video/x-fake;base64,` + base64.StdEncoding.EncodeToString(file) + `"></video>
<script>
v.oncanplaythrough=()=>document.body.dataset.ready='1';
document.addEventListener('visibilitychange',()=>{if(document.hidden) v.pause()});
window.onblur=()=>v.pause();
</script>`
	ld := &netload.Loader{Client: &http.Client{Transport: youtubePlaybackTransport{page}}}
	tp := newTestPage(t, false, func(c *Config) { c.ScriptingEnabled, c.Loader = true, ld })
	tp.Navigate("https://www.youtube.com/watch?v=synthetic-test")
	tp.waitFor("synthetic player ready", func(d *Doc) bool {
		return d.Document().Body() != nil && d.Document().Body().HasAttribute("data-ready")
	})
	tp.do(func(d *Doc) { d.ds.mediaWin().MediaCommand(d.Document().GetElementByID("v"), "play", 0) })
	tp.waitFor("playing before hiding", func(d *Doc) bool {
		st, ok := d.ds.mediaWin().MediaElementState(d.Document().GetElementByID("v"))
		return ok && !st.Paused && st.Current > 0.1
	})
	tp.SetVisible(false)
	tp.Eval(`document.body.dataset.visibility=document.visibilityState+':'+document.hidden; v.pause();`)
	tp.waitFor("background player keeps advancing", func(d *Doc) bool {
		st, ok := d.ds.mediaWin().MediaElementState(d.Document().GetElementByID("v"))
		return tp.hidden && d.Document().Body().GetAttr("data-visibility") == "visible:false" && ok && !st.Paused && st.Current > 0.4
	})
	tp.do(func(d *Doc) { d.ds.mediaWin().MediaCommand(d.Document().GetElementByID("v"), "pause", 0) })
	tp.waitFor("user can pause the hidden player", func(d *Doc) bool {
		st, ok := d.ds.mediaWin().MediaElementState(d.Document().GetElementByID("v"))
		return ok && st.Paused
	})
	tp.SetVisible(true)
}
