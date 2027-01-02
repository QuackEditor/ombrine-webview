//go:build linux && !android && !nogpu

package host

import (
	"browser/engine"
	"browser/netload"
	gpusandbox "browser/platform/gpu/sandbox"
	"browser/profile"
	"browser/tabproc/proto"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestTabWebGLHardwarePolicy(t *testing.T) {
	skipUnavailable(t)
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "")
	for _, tc := range []struct{ gpu, media bool }{{false, false}, {true, false}, {true, true}} {
		gpu := tc.gpu
		t.Run(fmt.Sprintf("gpu-%t-media-%t", gpu, tc.media), func(t *testing.T) {
			if gpu {
				if _, err := gpusandbox.Detect(""); err != nil {
					t.Skipf("no render node: %v", err)
				}
			}
			p := profile.OpenInMemory()
			defer p.Close()
			engine.SetHWVideoMode(p.Prefs(), engine.HWVideoOff)
			if tc.media {
				engine.SetHWVideoMode(p.Prefs(), engine.HWVideoAll)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<body style="margin:0"><canvas id="c" width="64" height="64"></canvas><canvas id="d" width="64" height="64"></canvas><script>var g=document.getElementById('c').getContext('webgl');g.clearColor(0,1,0,1);g.clear(g.COLOR_BUFFER_BIT);var h=document.getElementById('d').getContext('webgl');h.clearColor(0,1,0,1);h.clear(h.COLOR_BUFFER_BIT);g.clear(g.COLOR_BUFFER_BIT);document.title='rendered';</script>`)
			}))
			defer srv.Close()
			if gpu {
				engine.SetGPUMode(p.Prefs(), engine.GPUModeAll)
			}
			watch := newWatcher()
			tab, err := Start(Options{InitialURL: srv.URL, Profile: p, W: 100, H: 100, Loader: netload.NewLoader(), Scripting: true, OnFrame: watch.onFrame, OnState: watch.onState, Stderr: os.Stderr})
			if err != nil {
				t.Fatal(err)
			}
			defer tab.Close()
			if err = tab.Navigate(srv.URL); err != nil {
				t.Fatal(err)
			}
			watch.until(t, "WebGL pixels and backend", func(s proto.State, img *image.RGBA) bool {
				return s.Title == "rendered" && img != nil && green(img.RGBAAt(10, 10)) && ((!gpu && s.GPUContexts == 0) || (gpu && s.GPUContexts == 2))
			})
		})
	}
}
