package host

import (
	"testing"
	"time"

	"browser/platform"
)

// Paste in the browser's context menu or touch selection toolbar allows
// one clipboard read, as a paste shortcut does.
func TestMenuPasteAllowsOneRead(t *testing.T) {
	tab := &Tab{}
	if ok, _ := tab.mayRead(); ok {
		t.Fatal("read allowed without a paste")
	}
	tab.notePasteCommand()
	if ok, _ := tab.mayRead(); !ok {
		t.Fatal("menu paste did not allow a read")
	}
	if ok, _ := tab.mayRead(); ok {
		t.Fatal("a second read allowed")
	}
}

// The input that opens a menu in the engine is what lets the tab open
// one in the browser.
func TestMenuInput(t *testing.T) {
	cases := []struct {
		ev   platform.Event
		want bool
	}{
		{platform.MouseEvent{Kind: platform.MouseUp, Button: platform.ButtonRight}, true},
		{platform.MouseEvent{Kind: platform.MouseDown, Button: platform.ButtonRight}, true},
		{platform.MouseEvent{Kind: platform.MouseUp, Button: platform.ButtonLeft}, false},
		{platform.MouseEvent{Kind: platform.MouseMove, Button: platform.ButtonRight}, false},
		{platform.KeyEvent{Key: "ContextMenu", Down: true, Mods: platform.ModShift}, true},
		{platform.KeyEvent{Key: "F10", Down: true, Mods: platform.ModShift}, true},
		{platform.KeyEvent{Key: "F10", Down: true}, false}, // the engine needs Shift
		{platform.KeyEvent{Key: "ContextMenu", Down: true}, false},
		{platform.KeyEvent{Key: "F10", Down: true, Mods: platform.ModShift | platform.ModCtrl}, false},
		{platform.KeyEvent{Key: "F10", Down: true, Mods: platform.ModShift, Repeat: true}, false},
		{platform.KeyEvent{Key: "a", Down: true}, false},
	}
	for _, c := range cases {
		tab := &Tab{}
		tab.noteMenuInput(c.ev)
		if got := !tab.menu.asked.IsZero(); got != c.want {
			t.Errorf("%#v: asked %v, want %v", c.ev, got, c.want)
		}
	}
}

// Copy or Cut chosen in the browser's menu lets the copy that follows be
// written, however long ago the last click was; without it, a copy
// after the activation window is dropped.
func TestMenuCopyAllowsWrite(t *testing.T) {
	for _, chosen := range []bool{false, true} {
		tab := &Tab{o: Options{Clipboard: nopClip{}}}
		tab.clip.writing = true                     // no writer goroutine: the test reads what waits
		tab.act.last = time.Now().Add(-time.Minute) // a click long ago
		if chosen {
			tab.noteMenuCommand("cut")
		}
		tab.clipWrite("text", true)
		if got := tab.clip.pending != nil && *tab.clip.pending == "text"; got != chosen {
			t.Errorf("menu cut %v: copy queued %v", chosen, got)
		}
	}
}

type nopClip struct{}

func (nopClip) ReadClipboard() (string, error) { return "", nil }
func (nopClip) WriteClipboard(string) error    { return nil }
