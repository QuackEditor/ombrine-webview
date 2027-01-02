package terminal

import (
	"strings"
	"testing"

	"browser/tui/vt"
)

func rowText(s Snapshot, y int) string {
	var b strings.Builder
	for x := 0; x < len(s.Cells[y]); x++ {
		c := s.Cells[y][x]
		if c.W == 0 {
			continue
		}
		r := c.R
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " ")
}

func TestEmulatorTextWrapAndScrollback(t *testing.T) {
	e := New(10, 3)
	e.Feed([]byte("hello world\r\nline2\r\nline3\r\nline4"))
	s := e.Snapshot()
	if got := rowText(s, 0); got != "line2" {
		t.Errorf("row0 = %q, want line2", got)
	}
	if got := rowText(s, 1); got != "line3" {
		t.Errorf("row1 = %q, want line3", got)
	}
	if got := rowText(s, 2); got != "line4" {
		t.Errorf("row2 = %q, want line4", got)
	}
	if s.History != 2 {
		t.Errorf("history = %d, want 2", s.History)
	}
	if !e.ScrollBy(2) {
		t.Fatal("ScrollBy(2) did not move")
	}
	s = e.Snapshot()
	if got := rowText(s, 0); got != "hello worl" {
		t.Errorf("scrolled row0 = %q", got)
	}
	if got := rowText(s, 1); got != "d" {
		t.Errorf("scrolled row1 = %q", got)
	}
	if got := rowText(s, 2); got != "line2" {
		t.Errorf("scrolled row2 = %q", got)
	}
}

func TestEmulatorCSIAndColors(t *testing.T) {
	e := New(20, 5)
	// bold red "X" at 3,2; 256 colour "Y"; true colour "Z"; clear line.
	e.Feed([]byte("\x1b[2;3H\x1b[1;31mX\x1b[38;5;196mY\x1b[38;2;1;2;3mZ\x1b[0m"))
	s := e.Snapshot()
	c := s.Cells[1][2]
	if c.R != 'X' || c.Attr&AttrBold == 0 || c.FG != vt.Indexed(1) {
		t.Errorf("X cell = %+v", c)
	}
	if got := s.Cells[1][3].FG; got != vt.Indexed(196) {
		t.Errorf("Y fg = %v", got)
	}
	if got := s.Cells[1][4].FG; got != vt.RGB(1, 2, 3) {
		t.Errorf("Z fg = %v", got)
	}
	if s.CursorOnScreen != true || s.CursorX != 5 || s.CursorY != 1 {
		t.Errorf("cursor = %d,%d on=%v", s.CursorX, s.CursorY, s.CursorOnScreen)
	}
	e.Feed([]byte("\x1b[2;3H\x1b[K"))
	s = e.Snapshot()
	if got := rowText(s, 1); got != "" {
		t.Errorf("line after EL = %q", got)
	}
}

func TestEmulatorAltScreenAndTitle(t *testing.T) {
	e := New(20, 3)
	e.Feed([]byte("main\x1b]0;hello title\x07"))
	if got := e.Title(); got != "hello title" {
		t.Errorf("title = %q", got)
	}
	if got := e.Modes(); !got.AutoWrap || !got.CursorVisible {
		t.Errorf("default modes = %+v", got)
	}
	e.Feed([]byte("\x1b[?1049hALT"))
	s := e.Snapshot()
	if got := rowText(s, 0); got != "ALT" {
		t.Errorf("alt row = %q", got)
	}
	if s.History != 0 {
		t.Errorf("alt history = %d", s.History)
	}
	e.Feed([]byte("\x1b[?1049l"))
	s = e.Snapshot()
	if got := rowText(s, 0); got != "main" {
		t.Errorf("main after alt = %q", got)
	}
}

func TestEmulatorReplyAndModes(t *testing.T) {
	e := New(20, 5)
	if got := string(e.Feed([]byte("\x1b[c"))); got != "\x1b[?1;2c" {
		t.Errorf("DA reply = %q", got)
	}
	e.SetCellPixels(8, 16)
	if got := string(e.Feed([]byte("\x1b[16t"))); got != "\x1b[6;16;8t" {
		t.Errorf("16t reply = %q", got)
	}
	if got := string(e.Feed([]byte("\x1b[3;4H\x1b[6n"))); got != "\x1b[3;4R" {
		t.Errorf("DSR reply = %q", got)
	}
	e.Feed([]byte("\x1b[?1h\x1b[?1000;1006;2004;1004h\x1b[4h\x1b[20h"))
	m := e.Modes()
	if !m.AppCursor || m.MouseMode != 1000 || !m.MouseSGR || !m.BracketedPaste || !m.FocusEvents || !m.Insert || !m.Newline {
		t.Errorf("modes = %+v", m)
	}
	e.Feed([]byte("\x1b[?1000l"))
	if e.Modes().MouseMode != 0 {
		t.Errorf("mouse mode still %d", e.Modes().MouseMode)
	}
}

func TestEmulatorWideAndCombining(t *testing.T) {
	e := New(10, 2)
	e.Feed([]byte("a\u0301界b"))
	s := e.Snapshot()
	if c := s.Cells[0][0]; c.R != 'a' || c.Comb != "\u0301" {
		t.Errorf("combining cell = %+v", c)
	}
	if c := s.Cells[0][1]; c.R != '界' || c.W != 2 {
		t.Errorf("wide cell = %+v", c)
	}
	if c := s.Cells[0][2]; c.W != 0 {
		t.Errorf("wide continuation = %+v", c)
	}
	if c := s.Cells[0][3]; c.R != 'b' {
		t.Errorf("after wide = %+v", c)
	}
}

func TestEmulatorNoiseDoesNotPanic(t *testing.T) {
	e := New(40, 10)
	var x uint32 = 2463534242
	next := func() uint32 {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		return x
	}
	buf := make([]byte, 0, 256)
	for i := 0; i < 3000; i++ {
		buf = buf[:next()%256]
		for j := range buf {
			buf[j] = byte(next())
		}
		e.Feed(buf)
		if i%50 == 0 {
			_ = e.Snapshot()
			e.Resize(2+int(next()%60), 2+int(next()%20))
			e.ScrollBy(int(next()%21) - 10)
		}
	}
	_ = e.Snapshot()
	_ = e.Feed([]byte("\x1b[?1049h\x1b[?1049l\x1b[38;2;1;2;3mok\x1b[0m"))
}

func TestEmulatorResizeAndScrollRegion(t *testing.T) {
	e := New(10, 4)
	e.Feed([]byte("1\r\n2\r\n3\r\n4"))
	e.Resize(5, 3)
	s := e.Snapshot()
	if s.Cols != 5 || s.Rows != 3 {
		t.Fatalf("size = %dx%d", s.Cols, s.Rows)
	}
	if got := rowText(s, 0); got != "1" {
		t.Errorf("after resize row0 = %q", got)
	}
	e.Feed([]byte("\x1b[1;2r\x1b[2;1H\nX"))
	s = e.Snapshot()
	if got := rowText(s, 1); got != "X" {
		t.Errorf("scroll region row1 = %q, want X", got)
	}
	if got := rowText(s, 0); got != "2" {
		t.Errorf("scroll region row0 = %q, want 2", got)
	}
}
