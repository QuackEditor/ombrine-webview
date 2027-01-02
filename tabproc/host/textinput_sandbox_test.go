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
	"browser/tabproc/wire"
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

// A tab's text input reports stay in its viewport, claim a keyboard
// gesture once per user input, and are coalesced.
func TestTextInputReportLimits(t *testing.T) {
	var mu sync.Mutex
	var reps []TextInputReport
	var carets []image.Rectangle
	tab := &Tab{o: Options{
		OnTextInputState: func(r TextInputReport) { mu.Lock(); reps = append(reps, r); mu.Unlock() },
		OnCaretRect: func(r image.Rectangle, ok bool) {
			mu.Lock()
			if ok {
				carets = append(carets, r)
			} else {
				carets = append(carets, image.Rectangle{})
			}
			mu.Unlock()
		}}}
	tab.layout.W, tab.layout.H = 300, 200
	report := func(seq uint64, gesture bool) {
		tab.textInput(wire.Msg{Payload: proto.TextInput{Focused: true, FocusSeq: seq, Gesture: gesture,
			State: platform.TextInputState{Rect: image.Rect(10, -50, 12, -30), FieldRect: image.Rect(-100, 10, 400, 40), CompStart: -1, CompEnd: -1}}.Encode()})
		time.Sleep(3 * textReportGap)
	}
	last := func() TextInputReport { mu.Lock(); defer mu.Unlock(); return reps[len(reps)-1] }
	report(1, true)
	if r := last(); r.Gesture || r.State.FieldRect != image.Rect(0, 10, 300, 40) || !r.State.Rect.Empty() {
		t.Fatalf("first report %+v", r)
	}
	tab.activated()
	report(2, true)
	if !last().Gesture {
		t.Fatal("gesture after input refused")
	}
	report(2, true) // the same focus keeps it
	if !last().Gesture {
		t.Fatal("same focus lost its gesture")
	}
	report(3, true) // another focus needs another input
	if last().Gesture {
		t.Fatal("one input opened the keyboard twice")
	}
	report(2, true) // nor does an earlier focus come back with its gesture
	if last().Gesture {
		t.Fatal("a spent focus reopened the keyboard")
	}
	tab.caretRect(wire.Msg{Payload: proto.CaretRect{Rect: image.Rect(5, -40, 7, -20), OK: true}.Encode()})
	time.Sleep(3 * textReportGap)
	mu.Lock()
	if len(carets) != 1 || carets[0] != (image.Rectangle{}) {
		t.Fatalf("caret above the page placed: %v", carets)
	}
	n := len(reps)
	mu.Unlock()
	for i := range 1000 {
		tab.textInput(wire.Msg{Payload: proto.TextInput{Focused: true, FocusSeq: uint64(10 + i%2)}.Encode()})
	}
	time.Sleep(5 * textReportGap)
	mu.Lock()
	defer mu.Unlock()
	if got := len(reps) - n; got > 3 {
		t.Fatalf("%d reports delivered for a burst", got)
	}
}

// No input method callback runs after Close returned.
func TestTextInputNoCallbackAfterClose(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	tab := &Tab{o: Options{
		OnTextInputState: func(TextInputReport) { mu.Lock(); calls++; mu.Unlock() },
		OnCaretRect:      func(image.Rectangle, bool) { mu.Lock(); calls++; mu.Unlock() },
	}}
	tab.layout.W, tab.layout.H = 300, 200
	tab.text.last = time.Now() // the reports wait for the gap
	tab.textInput(wire.Msg{Payload: proto.TextInput{Focused: true, State: platform.TextInputState{CompStart: -1, CompEnd: -1}}.Encode()})
	tab.caretRect(wire.Msg{Payload: proto.CaretRect{Rect: image.Rect(1, 1, 2, 2), OK: true}.Encode()})
	tab.stateMu.Lock()
	tab.closed = true // what Close records before it returns
	tab.stateMu.Unlock()
	time.Sleep(3 * textReportGap)
	mu.Lock()
	defer mu.Unlock()
	if calls != 0 {
		t.Fatalf("%d callbacks after close", calls)
	}
}
