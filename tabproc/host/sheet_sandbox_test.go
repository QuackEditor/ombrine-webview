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
	"browser/tabproc/wire"
)

// A touch <select> in a tab process: a click asks the browser for its
// sheet, once, and the user's pick reaches the page.
func TestTabSelectSheet(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<body style="margin:0"><select id=s style="display:block;width:200px;height:60px">
<option>one<option>two<optgroup label=g><option>three</optgroup></select>
<script>s.onchange = () => document.title = "picked " + s.value; document.title = "ready";</script>`))
	}))
	defer srv.Close()
	sheets := make(chan proto.SelectSheet, 4)
	w := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnSelectSheet: func(_ *Tab, s proto.SelectSheet) { sheets <- s }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.MouseEvent{X: 50, Y: 30, Kind: platform.MouseMove})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 30, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 30, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	var s proto.SelectSheet
	select {
	case s = <-sheets:
	case <-time.After(15 * time.Second):
		t.Fatal("no sheet")
	}
	if len(s.Rows) != 4 || s.Rows[2].Option != -1 || s.Rows[3].Label != "three" || !s.Rows[0].Selected {
		t.Fatalf("rows %+v", s.Rows)
	}
	tab.SelectSheetDone(s.ID, []int{2})
	w.until(t, "the pick", func(st proto.State, _ *image.RGBA) bool { return st.Title == "picked three" })
}

// One sheet per user input: a tab's sheets without input are not shown.
func TestSheetNeedsInput(t *testing.T) {
	shown := 0
	tab := &Tab{o: Options{OnPickerSheet: func(*Tab, proto.PickerSheet) { shown++ }}}
	msg := func() { tab.pickerSheet(wireMsg(proto.PickerSheet{ID: 1, Kind: "date"}.Encode())) }
	msg()
	if shown != 0 {
		t.Fatal("a sheet without input")
	}
	tab.activated()
	msg()
	msg()
	if shown != 1 {
		t.Fatalf("%d sheets for one input", shown)
	}
}

func wireMsg(b []byte) wire.Msg { return wire.Msg{Payload: b} }

// Commands from the page menus: "allow text selection" lets the user
// select text the page made unselectable.
func TestTabAllowSelection(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<body style="margin:0;user-select:none"><p id=p style="font:40px sans-serif;margin:0">selectable</p>
<script>
document.title = "ready";
setInterval(() => { const s = String(getSelection()); if (s) document.title = "sel:" + s; }, 50);
</script>`))
	}))
	defer srv.Close()
	w := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.Command(proto.Command{Op: proto.CmdCaretBrowsing, N: 1})
	tab.Command(proto.Command{Op: proto.CmdAllowSelection})
	time.Sleep(200 * time.Millisecond)
	drag := func(kind platform.MouseKind, x int, b int) {
		tab.SendInput(platform.MouseEvent{X: x, Y: 20, Kind: kind, Button: platform.ButtonLeft, Buttons: b})
	}
	drag(platform.MouseMove, 2, 0)
	drag(platform.MouseDown, 2, platform.ButtonsLeft)
	for x := 10; x <= 200; x += 20 {
		drag(platform.MouseMove, x, platform.ButtonsLeft)
	}
	drag(platform.MouseUp, 200, 0)
	w.until(t, "a selection", func(s proto.State, _ *image.RGBA) bool { return strings.HasPrefix(s.Title, "sel:") })
}
