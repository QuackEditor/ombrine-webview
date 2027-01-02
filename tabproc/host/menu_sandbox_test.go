package host

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// The context menu and the long press of a page in a sandboxed tab: the
// browser gets the menu for a right click, runs its commands, copies its
// image; a long press selects a word (with a touch selection the
// browser can act on) or opens the menu on a link.
func TestTabContextMenu(t *testing.T) {
	skipUnavailable(t)
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	img.Set(1, 1, color.RGBA{R: 200, G: 10, B: 20, A: 255})
	var pb bytes.Buffer
	png.Encode(&pb, img)
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pb.Bytes())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;font:20px sans-serif">
<a href="/next" style="position:absolute;left:0;top:0;width:100px;height:30px;display:block">a link</a>
<img src="` + src + `" style="position:absolute;left:0;top:40px;width:30px;height:20px">
<textarea style="position:absolute;left:0;top:70px;width:200px;height:40px;font:20px sans-serif" oninput="document.title='len '+this.value.length">hello world</textarea>
<p style="position:absolute;left:0;top:130px;margin:0;width:300px">Wonderful words</p>
<script>onload = () => { document.title = "ready" } // after the image decoded</script>`))
	}))
	defer srv.Close()
	menus := make(chan proto.ContextMenu, 8)
	sels := make(chan proto.TouchSelection, 64)
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnContextMenu: func(m proto.ContextMenu, _ Opener) { menus <- m }, OnTouchSelection: func(s proto.TouchSelection) { sels <- s }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, img *image.RGBA) bool { return s.Title == "ready" && img != nil })
	menu := func(what string) proto.ContextMenu {
		t.Helper()
		select {
		case m := <-menus:
			return m
		case <-time.After(10 * time.Second):
			t.Fatalf("no menu for %s", what)
		}
		return proto.ContextMenu{}
	}
	right := func(x, y int) {
		tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseMove})
		tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseDown, Button: platform.ButtonRight, Buttons: platform.ButtonsRight})
		tab.SendInput(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseUp, Button: platform.ButtonRight})
	}

	right(10, 10)
	if m := menu("the link"); m.LinkURL != srv.URL+"/next" || m.PageURL != srv.URL+"/" || m.FrameURL != srv.URL+"/" {
		t.Errorf("link menu %+v", m)
	} else {
		ref := tab.MiscCall(proto.Misc{Op: "inspect", ID: m.ID}).Text
		if ref == "" {
			t.Fatal("missing menu element")
		}
		el, ok := tab.InspectDOM(t.Context(), engine.DOMQuery{Ref: ref})
		if !ok || len(el.Path) == 0 || el.Path[len(el.Path)-1].Label != "a" || !el.Rendered || len(el.Style) == 0 {
			t.Fatalf("missing link details: %+v", el)
		}
		tree, ok := tab.InspectDOM(t.Context(), engine.DOMQuery{})
		if !ok || tree.Tree == nil || len(tree.Tree.Rows) == 0 {
			t.Fatal("missing DOM tree")
		}
		found, ok := tab.InspectDOM(t.Context(), engine.DOMQuery{Selector: "a", Commit: tree.Commit})
		if !ok || found.Ref != ref {
			t.Fatal("selector and menu disagree")
		}
	}

	right(10, 50)
	m := menu("the image")
	if !strings.HasPrefix(m.ImageURL, "data:image/png") || !m.ImageLoaded {
		t.Errorf("image menu %+v", m)
	}
	got, err := tab.ContextImage(m.ID)
	if err != nil || got.Rect.Dx() != 3 || got.Rect.Dy() != 2 || got.RGBAAt(1, 1) != (color.RGBA{R: 200, G: 10, B: 20, A: 255}) {
		t.Errorf("copied image %v %v", got, err)
	}

	right(20, 85)
	m = menu("the text field")
	if !m.Editable || !m.CanSelectAll {
		t.Errorf("field menu %+v", m)
	}
	tab.ContextCommand(m.ID, "selectall", "")
	right(20, 85) // one command per menu, as in the browser's
	m = menu("the selected field")
	if !m.CanDelete {
		t.Errorf("selected field menu %+v", m)
	}
	tab.ContextCommand(m.ID, "delete", "")
	w.until(t, "the field emptied by the menu", func(s proto.State, _ *image.RGBA) bool { return s.Title == "len 0" })

	// a long press on text: a word and a touch selection
	if r := <-tab.LongPress(20, 140, 0); r != 2 { // engine.TouchPressSelection
		t.Fatalf("long press on text: %d", r)
	}
	waitSel := func(what string, ok func(proto.TouchSelection) bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case s := <-sels:
				if ok(s) {
					return
				}
			case <-deadline:
				t.Fatalf("no touch selection: %s", what)
			}
		}
	}
	waitSel("the word", func(s proto.TouchSelection) bool { return s.Active && s.Text == "Wonderful" })
	tab.TouchSelectionCommand("selectall")
	waitSel("select all", func(s proto.TouchSelection) bool { return s.Active && strings.Contains(s.Text, "Wonderful words") })
	tab.TouchSelectionClear(true)
	waitSel("cleared", func(s proto.TouchSelection) bool { return !s.Active })

	// a long press on the link: its menu
	if r := <-tab.LongPress(10, 10, 0); r != 1 { // engine.TouchPressMenu
		t.Fatalf("long press on the link: %d", r)
	}
	if m := menu("the long press"); m.LinkURL != srv.URL+"/next" {
		t.Errorf("long press menu %+v", m)
	}
}

// On a tall page the touch selection's end lies far below the viewport
// (and the browser's old ±32768 bound): the tab keeps running and the
// browser gets the selection.
//
// A navigation then clears it.
func TestTabTallSelection(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><body style="margin:0;font:20px sans-serif"><p style="margin:0">Wonderful words</p>
<div style="height:60000px"></div><p>the end</p><script>onload = () => { document.title = "ready" } // after the image decoded</script>`))
	}))
	defer srv.Close()
	sels := make(chan proto.TouchSelection, 64)
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnTouchSelection: func(s proto.TouchSelection) { sels <- s }})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	if r := <-tab.LongPress(20, 10, 0); r != 2 {
		t.Fatalf("long press: %d", r)
	}
	tab.TouchSelectionCommand("selectall")
	deadline := time.After(10 * time.Second)
	for {
		select {
		case s := <-sels:
			if s.Active && s.End.Max.Y > 40000 {
				if e := tab.Exit(); e.Reason != ExitRunning {
					t.Fatalf("exit %+v", e)
				}
				// A navigation with the selection shown: the handles go
				// (and the commit does not hang on the browser's lock).
				if err := tab.Navigate(srv.URL + "/next"); err != nil {
					t.Fatal(err)
				}
				w.until(t, "the next page", func(s proto.State, _ *image.RGBA) bool { return strings.HasSuffix(s.URL, "/next") })
				for {
					select {
					case s := <-sels:
						if !s.Active {
							return
						}
					case <-time.After(10 * time.Second):
						t.Fatal("the selection stayed after the navigation")
					}
				}
			}
		case <-deadline:
			t.Fatalf("no tall selection (exit %+v)", tab.Exit())
		}
	}
}
