//go:build (linux && !android && !nogpu) || (windows && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

type fakeClipboard struct {
	mu     sync.Mutex
	text   string
	writes int
}

func (c *fakeClipboard) ReadClipboard() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}

func (c *fakeClipboard) WriteClipboard(s string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text, c.writes = s, c.writes+1
	return nil
}

func (c *fakeClipboard) get() (string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, c.writes
}

// A tab's page copies to the system clipboard after the user's click,
// and Ctrl+V pastes the system clipboard's text into a text field; a
// copy at load, without the user, writes nothing.
func TestTabClipboard(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><title>t</title><body style="margin:0">
<button id=b style="display:block;width:300px;height:80px">copy</button>
<textarea id=ta style="display:block;width:300px;height:80px"></textarea>
<script>
navigator.clipboard.writeText("at load").catch(() => {})
b.onclick = () => navigator.clipboard.writeText(` + "`big:${'x'.repeat(300000)}`" + `).then(() => document.title = "copied", e => document.title = "copy failed " + e)
ta.oninput = () => document.title = "pasted " + ta.value.length + " " + ta.value.slice(0, 12)
</script>`))
	}))
	defer srv.Close()
	clip := &fakeClipboard{text: "system text"}
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState, Clipboard: clip})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/")
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "t" && img != nil })
	time.Sleep(200 * time.Millisecond)
	if text, n := clip.get(); n != 0 {
		t.Fatalf("copied without the user: %q", text)
	}

	click(tab, 100, 40)
	w.until(t, "the copy", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "cop") })
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, n := clip.get(); n > 0 {
			break
		}
	}
	if text, n := clip.get(); n != 1 || len(text) != 300004 || !strings.HasPrefix(text, "big:xxx") {
		t.Fatalf("after the click: %d writes, %d bytes", n, len(text))
	}

	clip.WriteClipboard("pasted text")
	click(tab, 100, 120) // focus the text field
	tab.SendInput(platform.KeyEvent{Key: "v", Code: "KeyV", Mods: platform.ModCtrl, Down: true})
	tab.SendInput(platform.KeyEvent{Key: "v", Code: "KeyV", Mods: platform.ModCtrl})
	w.until(t, "the paste", func(s proto.State, _ *image.RGBA) bool { return s.Title == "pasted 11 pasted text" })
}
