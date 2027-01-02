package ui

import (
	"image"
	"runtime"
	"strings"
	"testing"

	"browser/platform"
	"browser/terminal"
)

func TestEncodeTerminalPaste(t *testing.T) {
	const clipboard = "café\r\n\tsecond\nline\x00\x1b\x7f\u009b\x03"
	for _, tc := range []struct {
		bracketed bool
		want      string
	}{
		{true, "\x1b[200~café\r\tsecond\rline\x1b[201~"},
		{false, "café  second line"},
	} {
		if got := string(encodeTerminalPaste(clipboard, tc.bracketed)); got != tc.want {
			t.Errorf("bracketed=%v: got %q, want %q", tc.bracketed, got, tc.want)
		}
	}
}

func TestEncodeTerminalModifierKeys(t *testing.T) {
	for _, k := range []string{"Shift", "Control", "Alt", "Meta", "AltGraph", "CapsLock", "NumLock", "Dead", "Process", "Compose"} {
		ev := platform.KeyEvent{Key: k, Mods: platform.ModCtrl | platform.ModAlt | platform.ModShift, Down: true}
		if got := encodeTerminalKey(ev, terminal.Modes{}); len(got) != 0 {
			t.Errorf("%s alone encoded to %q, want nothing", k, got)
		}
	}
	if got := encodeTerminalKey(platform.KeyEvent{Key: "c", Mods: platform.ModCtrl, Down: true}, terminal.Modes{}); string(got) != "\x03" {
		t.Errorf("Ctrl+C encoded to %q, want 0x03", got)
	}
	if got := encodeTerminalKey(platform.KeyEvent{Key: "a", Text: "a", Down: true}, terminal.Modes{}); string(got) != "a" {
		t.Errorf("a encoded to %q, want a", got)
	}
}

func TestTerminalShortcutAndMenuHint(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals are only implemented on Linux")
	}
	t.Setenv("SHELL", "/bin/sh")
	h := newKbdHarness(t, "about:blank")
	h.onUI(func(b *Browser) {
		var hint string
		for _, it := range b.menuItems() {
			if it.id == "terminal" {
				hint = it.hint
			}
		}
		if hint == "" {
			t.Error("New terminal menu item has no shortcut hint")
		}
	})
	h.key("t", accelMod()|platform.ModAlt)
	h.waitFor("terminal from shortcut", func(b *Browser) bool {
		return len(b.tabs) == 1 && terminalPageOf(b.cur()) != nil
	})
	// The shortcut still works while a terminal owns the keyboard.
	h.key("t", accelMod()|platform.ModAlt)
	h.waitFor("second terminal from shortcut", func(b *Browser) bool {
		return len(b.tabs) == 2 && terminalPageOf(b.cur()) != nil && terminalPageOf(b.tabs[0]) != nil
	})
}

func terminalText(tp *terminalPage) string {
	if tp == nil || tp.emu == nil {
		return ""
	}
	s := tp.emu.Snapshot()
	var b strings.Builder
	for _, row := range s.Cells {
		for _, c := range row {
			if c.W == 0 {
				continue
			}
			r := c.R
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestTerminalTabRunsShellAndNavigatesAway(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals are only implemented on Linux")
	}
	t.Setenv("SHELL", "/bin/sh")
	h := newKbdHarness(t, "about:blank")
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "about:terminal") })
	h.waitFor("terminal tab", func(b *Browser) bool {
		return terminalPageOf(b.cur()) != nil
	})
	// Type a command into the shell.
	for _, r := range "printf 'TERMOK\\n'" {
		k := string(r)
		h.key(k, 0)
	}
	h.waitFor("shell prompt", func(b *Browser) bool {
		tp := terminalPageOf(b.cur())
		if tp == nil {
			return false
		}
		return strings.Contains(terminalText(tp), "printf 'TERMOK")
	})
	h.key("Enter", 0)
	h.waitFor("command output", func(b *Browser) bool {
		tp := terminalPageOf(b.cur())
		if tp == nil {
			return false
		}
		return strings.Contains(terminalText(tp), "TERMOK")
	})
	// The page renders a frame (terminal background, then glyphs).
	h.onUI(func(b *Browser) {
		tp := terminalPageOf(b.cur())
		if tp == nil {
			t.Fatal("no terminal page")
		}
		tp.ReadFrame(func(img *image.RGBA, _ image.Rectangle) {
			if img == nil || img.Rect.Dx() < 100 || img.Rect.Dy() < 100 {
				t.Fatalf("terminal frame = %v", img)
			}
			if c := img.RGBAAt(0, 0); c.R != 12 || c.G != 12 || c.B != 12 {
				t.Errorf("terminal background = %v, want dark", c)
			}
			// TERMOK text must have painted some lighter pixels.
			light := false
			for y := 0; y < img.Rect.Dy() && !light; y += 2 {
				for x := 0; x < img.Rect.Dx(); x += 2 {
					if c := img.RGBAAt(x, y); c.R > 80 {
						light = true
						break
					}
				}
			}
			if !light {
				t.Error("terminal frame has no text pixels")
			}
		})
	})
	// Select TERMOK with a mouse drag, then copy it with Ctrl+Shift+C.
	h.onUI(func(b *Browser) {
		tp := terminalPageOf(b.cur())
		if tp == nil {
			return
		}
		snap := tp.emu.Snapshot()
		found := false
		for y, row := range snap.Cells {
			var line []rune
			for _, c := range row {
				if c.W == 0 {
					continue
				}
				r := c.R
				if r == 0 {
					r = ' '
				}
				line = append(line, r)
			}
			x := strings.Index(string(line), "TERMOK")
			if x < 0 {
				continue
			}
			tp.mu.Lock()
			tp.selAnchorX, tp.selAnchorY = x, y
			tp.selX, tp.selY = x+5, y
			tp.selActive = true
			tp.mu.Unlock()
			found = true
			break
		}
		if !found {
			t.Error("TERMOK not found for selection")
		}
	})
	h.key("c", platform.ModCtrl|platform.ModShift)
	h.waitFor("clipboard copy", func(b *Browser) bool {
		s, _ := h.win.ReadClipboard()
		return strings.TrimSpace(s) == "TERMOK"
	})
	// Paste through the clipboard.
	h.win.WriteClipboard("echo PASTED")
	h.key("v", platform.ModCtrl|platform.ModShift)
	h.key("Enter", 0)
	h.waitFor("pasted command", func(b *Browser) bool {
		tp := terminalPageOf(b.cur())
		if tp == nil {
			return false
		}
		return strings.Contains(terminalText(tp), "PASTED")
	})
	// Typing an address in the address bar replaces the terminal with a
	// normal page.
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "about:blank") })
	h.waitFor("navigated away", func(b *Browser) bool {
		c := b.cur()
		return c != nil && terminalPageOf(c) == nil && c.url == "about:blank"
	})
	if tp := terminalPageOf(h.b.cur()); tp != nil {
		t.Fatal("terminal still active after navigation")
	}
}
