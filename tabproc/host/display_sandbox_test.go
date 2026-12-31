package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
)

// The browser's display preferences reach the tab's pages: at start and
// when they change.
func TestTabDisplayPrefs(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<script>
var d = matchMedia("(prefers-color-scheme: dark)"), m = matchMedia("(prefers-reduced-motion: reduce)");
function show() { document.title = (d.matches ? "dark" : "light") + " " + (m.matches ? "reduce" : "motion"); }
d.addEventListener("change", show); m.addEventListener("change", show); show();
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		Display: proto.Display{PrefersDark: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "dark at start", func(s proto.State, _ *image.RGBA) bool { return s.Title == "dark motion" })
	tab.SetDisplay(proto.Display{PrefersDark: false, ReducedMotion: true})
	w.until(t, "the change", func(s proto.State, _ *image.RGBA) bool { return s.Title == "light reduce" })
}
