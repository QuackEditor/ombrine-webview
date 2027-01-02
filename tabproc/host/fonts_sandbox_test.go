//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"browser/netload"
	"browser/platform/sandbox"
	"browser/tabproc/proto"
)

// A font in the user's font directory is used by a page in a tab
// process, which itself gets no HOME: the sandbox hands it the font
// directories (Linux, Android, macOS; not Windows yet).
func TestTabUserFonts(t *testing.T) {
	skipUnavailable(t)
	font, err := os.ReadFile("../../testdata/oracle/fonts/wfnarrow.ttf")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".local", "share", "fonts")
	switch runtime.GOOS {
	case "darwin":
		dir = filepath.Join(home, "Library", "Fonts")
	case "windows":
		t.Skip("Windows tabs do not get the user's fonts yet")
	case "android":
		t.Skip("Android has no per-user font directory (system fonts only, in one process too)")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wfnarrow.ttf"), font, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<canvas id=c></canvas><script>
var x = document.getElementById("c").getContext("2d"), r = [];
for (var f of ["'WF Narrow', serif", "serif"]) { x.font = "40px " + f; r.push(x.measureText("Mimic WWW iii").width.toFixed(1)); }
document.title = "w " + r.join(" ");
</script>`))
	}))
	defer srv.Close()
	modes := []bool{false}
	if runtime.GOOS == "linux" {
		modes = append(modes, true) // also the Android sandbox
	}
	for _, seccomp := range modes {
		w := newWatcher()
		o := Options{W: 64, H: 64, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState}
		if seccomp {
			o.Require, o.TestSeccompOnly = sandbox.Reduced, true
		}
		tab, err := Start(o)
		if err != nil {
			t.Fatal(err)
		}
		tab.Navigate(srv.URL)
		w.until(t, "the widths", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "w ") })
		w.mu.Lock()
		f := strings.Fields(w.state.Title)
		w.mu.Unlock()
		tab.Close()
		if len(f) != 3 || f[1] == f[2] {
			t.Errorf("seccomp only %v: the user's font was not used (widths %v)", seccomp, f)
		}
	}
}
