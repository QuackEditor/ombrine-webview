package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// An input method in a tab process: composition events reach the page,
// the focused editable and its caret reach the browser, and a page's
// focus without the user's input claims no gesture.
func TestTabTextInput(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<input id=i style="width:200px">
<script>
let log = [];
i.addEventListener("compositionstart", () => log.push("start"));
i.addEventListener("compositionupdate", e => log.push("update:" + e.data));
i.addEventListener("compositionend", e => { log.push("end"); });
i.addEventListener("input", () => document.title = log.join(",") + "|" + i.value);
i.focus();
document.title = "ready";
</script>`))
	}))
	defer srv.Close()
	reports := make(chan TextInputReport, 64)
	carets := make(chan bool, 64)
	w := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnTextInputState: func(r TextInputReport) {
			select {
			case reports <- r:
			default:
			}
		},
		OnCaretRect: func(_ image.Rectangle, ok bool) {
			select {
			case carets <- ok:
			default:
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	deadline := time.After(10 * time.Second)
	for focused := false; !focused; {
		select {
		case r := <-reports:
			if r.Focused {
				focused = true
				if r.Gesture {
					t.Fatal("a script's focus claimed the user's gesture")
				}
			}
		case <-deadline:
			t.Fatal("no text input report for the focused field")
		}
	}
	tab.SendInput(platform.FocusEvent{Focused: true})
	tab.SendInput(platform.CompositionEvent{Kind: platform.CompositionStart})
	tab.SendInput(platform.CompositionEvent{Kind: platform.CompositionUpdate, Text: "にほ", Cursor: len("にほ")})
	tab.SendInput(platform.CompositionEvent{Kind: platform.CompositionEnd})
	tab.SendInput(platform.KeyEvent{Key: "日本", Text: "日本", Down: true})
	tab.SendInput(platform.KeyEvent{Key: "日本", Text: "日本"})
	w.until(t, "the committed text", func(s proto.State, _ *image.RGBA) bool {
		return strings.Contains(s.Title, "update:にほ") && strings.HasSuffix(s.Title, "|日本")
	})
	select {
	case <-carets:
	case <-time.After(5 * time.Second):
		t.Fatal("no caret report")
	}
}
