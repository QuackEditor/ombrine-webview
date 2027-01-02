// Package terminal implements the in-browser terminal: a VT/xterm-style
// screen emulator (Emulator), a PTY-backed child process (Session), and
// the small platform layer that starts a shell in a pseudo-terminal.
//
// The emulator handles the escape sequences that full-screen terminal
// programs (the text-mode browser, top, less, vim in a shell, ...) need:
// cursor movement, erase/scroll regions, SGR colours (16, 256 and true
// colour), the alternate screen, cursor visibility, bracketed paste, focus
// and SGR mouse reporting, tabs, character sets, scrollback, DA/DSR
// replies, and OSC window titles. Every byte of output is treated as
// untrusted: parser states, parameter counts, string lengths, history rows
// and cell counts are bounded.
package terminal

import (
	"strings"
	"sync"
	"unicode/utf8"

	"browser/tui/vt"
)

// Attr is a set of cell attributes.
type Attr uint8

// Cell attributes.
const (
	AttrBold Attr = 1 << iota
	AttrDim
	AttrItalic
	AttrUnderline
	AttrReverse
	AttrStrike
	attrMask = AttrBold | AttrDim | AttrItalic | AttrUnderline | AttrReverse | AttrStrike
)

// Cell is one character cell. R is the base rune (0 and ' ' are blank),
// Comb holds combining marks drawn on it, and W is 1 for a narrow cell,
// 2 for a wide cell (the next cell is its continuation with W=0), or 0
// for that continuation. FG and BG use the tui/vt colour representation.
type Cell struct {
	R    rune
	Comb string
	W    uint8
	FG   vt.Color
	BG   vt.Color
	Attr Attr
}

func blankCell() Cell { return Cell{R: ' ', W: 1} }

// Modes are the terminal modes a key encoder or mouse reporter needs.
type Modes struct {
	AppCursor      bool
	AppKeypad      bool
	BracketedPaste bool
	FocusEvents    bool
	MouseMode      int // 0, 1000, 1002, 1003
	MouseSGR       bool
	AutoWrap       bool
	CursorVisible  bool
	Insert         bool
	Origin         bool
	Newline        bool
	AltScreen      bool
}

// Snapshot is a copy of the visible screen for a renderer.
type Snapshot struct {
	Cols, Rows int
	Cells      [][]Cell
	// Cursor is in viewport coordinates (0-based); CursorOnScreen is false
	// when the cursor is scrolled out of view or hidden by the program.
	CursorX, CursorY int
	CursorOnScreen   bool
	CursorVisible    bool
	ViewOffset       int // lines scrolled up into the history
	History          int // lines of scrollback
	Title            string
	// LastRow is the index of the cursor's grid row in its buffer (for
	// callers that need to know whether the prompt is visible).
	LastRow int
}

// Limits. These bound what terminal output can allocate.
const (
	MaxCols         = 2048
	MaxRows         = 1024
	maxCells        = 1 << 20
	maxHistoryRows  = 4000
	maxHistoryCells = 2_000_000
	maxCSI          = 128
	maxOSC          = 64 << 10
)

type screenBuf struct {
	cells          [][]Cell
	x, y           int
	wrap           bool
	savedX, savedY int
	savedPen       Cell
	savedValid     bool
	scrollTop      int
	scrollBot      int
	tabs           []bool
}

type parserState uint8

const (
	stateGround parserState = iota
	stateEscape
	stateCSI
	stateOSC
	stateOSCEsc
	stateString
	stateStringEsc
	stateCharset
	stateHash
)

// Emulator is a VT-screen emulator. All methods are safe for concurrent
// use.
type Emulator struct {
	mu sync.Mutex

	cols, rows int
	main, alt  *screenBuf
	buf        *screenBuf
	inAlt      bool
	history    [][]Cell
	histCells  int
	viewOffset int
	title      string

	modes Modes
	pen   Cell
	// cellPW/PH are reported to CSI 16t/14t queries.
	cellPW, cellPH int

	state     parserState
	utf8buf   [4]byte
	utf8n     int
	utf8want  int
	lastRune  rune
	charset   [4]byte // 'B' ASCII, '0' DEC special graphics
	gl        int     // 0 = G0, 1 = G1 (SO/SI)
	charsetTo int     // stateCharset: G set index, -1 for % (ignore)

	csiPrefix   byte
	csiParams   []byte
	csiInter    []byte
	csiOverflow bool

	osc []byte
	// strKind is the introducer of the string being swallowed: 'P' DCS,
	// 'X' SOS, '^' PM, '_' APC (all ignored).
	strKind byte

	reply []byte
}

// New creates an emulator with the given size (default 80x24).
func New(cols, rows int) *Emulator {
	cols, rows = clampSize(cols, rows)
	e := &Emulator{
		cols: cols, rows: rows,
		modes:   Modes{AutoWrap: true, CursorVisible: true},
		charset: [4]byte{'B', 'B', 'B', 'B'},
	}
	e.main = newScreenBuf(cols, rows)
	e.alt = newScreenBuf(cols, rows)
	e.buf = e.main
	return e
}

func clampSize(cols, rows int) (int, int) {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	if cols > MaxCols {
		cols = MaxCols
	}
	if rows > MaxRows {
		rows = MaxRows
	}
	if cols*rows > maxCells {
		rows = max(1, maxCells/cols)
	}
	return cols, rows
}

func newScreenBuf(cols, rows int) *screenBuf {
	b := &screenBuf{
		cells:     make([][]Cell, rows),
		scrollBot: rows - 1,
		tabs:      make([]bool, cols),
	}
	for y := range b.cells {
		b.cells[y] = makeRow(cols)
	}
	for x := 0; x < cols; x += 8 {
		b.tabs[x] = true
	}
	return b
}

func makeRow(cols int) []Cell {
	row := make([]Cell, cols)
	for i := range row {
		row[i] = blankCell()
	}
	return row
}

// Size returns the grid size.
func (e *Emulator) Size() (cols, rows int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cols, e.rows
}

// SetCellPixels records the cell size in pixels for terminal queries.
func (e *Emulator) SetCellPixels(w, h int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	e.mu.Lock()
	e.cellPW, e.cellPH = w, h
	e.mu.Unlock()
}

// Title returns the latest OSC 0/2 window title.
func (e *Emulator) Title() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.title
}

// Modes returns the current terminal modes.
func (e *Emulator) Modes() Modes {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modes
}

// ResetView jumps the scrollback viewport back to the live screen.
func (e *Emulator) ResetView() {
	e.mu.Lock()
	e.viewOffset = 0
	e.mu.Unlock()
}

// ScrollBy moves the scrollback viewport by lines: positive shows older
// lines, negative newer lines. It reports whether the viewport moved.
func (e *Emulator) ScrollBy(lines int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inAlt {
		return false
	}
	old := e.viewOffset
	n := old + lines
	if n < 0 {
		n = 0
	}
	if n > len(e.history) {
		n = len(e.history)
	}
	e.viewOffset = n
	return n != old
}

// Resize changes the screen size, preserving as much content as fits.
func (e *Emulator) Resize(cols, rows int) {
	cols, rows = clampSize(cols, rows)
	e.mu.Lock()
	defer e.mu.Unlock()
	if cols == e.cols && rows == e.rows {
		return
	}
	e.resizeLocked(cols, rows)
}

func (e *Emulator) resizeLocked(cols, rows int) {
	oldRows := e.rows
	for _, b := range []*screenBuf{e.main, e.alt} {
		nc := make([][]Cell, rows)
		for y := 0; y < rows; y++ {
			nc[y] = makeRow(cols)
			if y < oldRows {
				copy(nc[y], b.cells[y])
			}
		}
		// Fix a wide character cut by the left/right edge.
		for y := 0; y < rows; y++ {
			for x := 0; x < cols; x++ {
				if nc[y][x].W == 2 && x+1 >= cols {
					nc[y][x] = blankCell()
				}
			}
			if cols > 0 && nc[y][cols-1].W == 0 {
				// orphan continuation
				nc[y][cols-1] = blankCell()
			}
		}
		b.cells = nc
		b.x = min(max(b.x, 0), cols-1)
		b.y = min(max(b.y, 0), rows-1)
		b.scrollTop, b.scrollBot = 0, rows-1
		b.wrap = false
		b.tabs = make([]bool, cols)
		for x := 0; x < cols; x += 8 {
			b.tabs[x] = true
		}
	}
	// Reflow the history rows to the new width. Trim first so a wide
	// resize cannot allocate more than the history cell budget.
	maxRows := min(maxHistoryRows, max(1, maxHistoryCells/cols))
	if drop := len(e.history) - maxRows; drop > 0 {
		copy(e.history, e.history[drop:])
		for i := len(e.history) - drop; i < len(e.history); i++ {
			e.history[i] = nil
		}
		e.history = e.history[:len(e.history)-drop]
		if e.viewOffset > 0 {
			e.viewOffset = max(0, e.viewOffset-drop)
		}
	}
	nh := make([][]Cell, len(e.history))
	for i, row := range e.history {
		r := makeRow(cols)
		copy(r, row)
		nh[i] = r
	}
	e.history = nh
	e.histCells = len(nh) * cols
	e.trimHistoryLocked()
	if e.viewOffset > len(e.history) {
		e.viewOffset = len(e.history)
	}
	e.cols, e.rows = cols, rows
}

// Feed consumes terminal output bytes and returns any replies that must
// be written back to the terminal (DA, DSR, window size queries, ...).
func (e *Emulator) Feed(p []byte) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reply = e.reply[:0]
	for _, b := range p {
		e.feedByte(b)
	}
	if len(e.reply) == 0 {
		return nil
	}
	out := append([]byte(nil), e.reply...)
	e.reply = e.reply[:0]
	return out
}

func (e *Emulator) feedByte(b byte) {
	switch e.state {
	case stateGround:
		e.groundByte(b)
	case stateEscape:
		e.escapeByte(b)
	case stateCSI:
		e.csiByte(b)
	case stateOSC:
		e.oscByte(b)
	case stateOSCEsc:
		if b == '\\' {
			e.finishOSC()
			e.state = stateGround
		} else if b == 0x07 {
			e.finishOSC()
			e.state = stateGround
		} else if b == 0x1b {
			e.state = stateOSCEsc
		} else {
			e.osc = e.osc[:0]
			e.state = stateEscape
			e.escapeByte(b)
		}
	case stateString:
		if b == 0x1b {
			e.state = stateStringEsc
		} else if b == 0x07 && e.strKind != 'P' {
			e.state = stateGround
		}
	case stateStringEsc:
		if b == '\\' {
			e.state = stateGround
		} else if b != 0x1b {
			e.state = stateString
		}
	case stateCharset:
		if e.charsetTo >= 0 && e.charsetTo < len(e.charset) {
			switch b {
			case '0':
				e.charset[e.charsetTo] = '0'
			default:
				e.charset[e.charsetTo] = 'B'
			}
		}
		e.state = stateGround
	case stateHash:
		if b == '8' { // DECALN: fill with E
			for y := 0; y < e.rows; y++ {
				for x := 0; x < e.cols; x++ {
					e.buf.cells[y][x] = Cell{R: 'E', W: 1, FG: e.pen.FG, BG: e.pen.BG, Attr: e.pen.Attr}
				}
			}
			e.buf.x, e.buf.y, e.buf.wrap = 0, 0, false
		}
		e.state = stateGround
	}
}

func (e *Emulator) utf8Reset(emit bool) {
	if e.utf8n > 0 {
		e.utf8n = 0
		if emit {
			e.printRune(utf8.RuneError)
		}
	}
}

func (e *Emulator) groundByte(b byte) {
	if b < 0x20 {
		e.utf8Reset(true)
		e.control(b)
		return
	}
	if b == 0x7f {
		return
	}
	if b < 0x80 {
		e.utf8Reset(true)
		e.printRune(e.mapCharset(b))
		return
	}
	// UTF-8.
	if e.utf8n == 0 {
		switch {
		case b&0xe0 == 0xc0:
			e.utf8want = 2
		case b&0xf0 == 0xe0:
			e.utf8want = 3
		case b&0xf8 == 0xf0:
			e.utf8want = 4
		default:
			e.printRune(utf8.RuneError)
			return
		}
		e.utf8buf[0] = b
		e.utf8n = 1
		return
	}
	if b&0xc0 != 0x80 {
		e.utf8Reset(true)
		e.groundByte(b)
		return
	}
	if e.utf8n < len(e.utf8buf) {
		e.utf8buf[e.utf8n] = b
		e.utf8n++
	}
	if e.utf8n >= e.utf8want {
		r, size := utf8.DecodeRune(e.utf8buf[:e.utf8n])
		if r == utf8.RuneError && size <= 1 {
			r = utf8.RuneError
		}
		e.utf8n, e.utf8want = 0, 0
		e.printRune(r)
	}
}

func (e *Emulator) mapCharset(b byte) rune {
	cs := e.charset[e.gl]
	if cs == '0' && b >= 0x5f && b <= 0x7e {
		if r, ok := decSpecial[b]; ok {
			return r
		}
	}
	return rune(b)
}

var decSpecial = map[byte]rune{
	'_': ' ', '`': '◆', 'a': '▒', 'b': '␉', 'c': '␌', 'd': '␍', 'e': '␊',
	'f': '°', 'g': '±', 'h': '␤', 'i': '␋', 'j': '┘', 'k': '┐', 'l': '┌',
	'm': '└', 'n': '┼', 'o': '⎺', 'p': '⎻', 'q': '─', 'r': '⎼', 's': '⎽',
	't': '├', 'u': '┤', 'v': '┴', 'w': '┬', 'x': '│', 'y': '≤', 'z': '≥',
	'{': 'π', '|': '≠', '}': '£', '~': '·',
}

func (e *Emulator) control(b byte) {
	switch b {
	case 0x07: // BEL
	case 0x08: // BS
		if e.buf.x > 0 {
			e.buf.x--
		}
		e.buf.wrap = false
	case 0x09: // HT
		e.tabForward(1)
	case 0x0a, 0x0b, 0x0c: // LF, VT, FF
		e.lineFeed()
	case 0x0d: // CR
		e.buf.x = 0
		e.buf.wrap = false
	case 0x0e:
		e.gl = 1
	case 0x0f:
		e.gl = 0
	case 0x1b:
		e.utf8Reset(true)
		e.state = stateEscape
	case 0x18, 0x1a: // CAN, SUB
		e.state = stateGround
	}
}

func (e *Emulator) escapeByte(b byte) {
	switch b {
	case '[':
		e.enterCSI()
		e.state = stateCSI
	case ']':
		e.osc = e.osc[:0]
		e.state = stateOSC
	case 'P', 'X', '^', '_':
		e.strKind = b
		e.state = stateString
	case '(':
		e.charsetTo = 0
		e.state = stateCharset
	case ')', '-':
		e.charsetTo = 1
		e.state = stateCharset
	case '*', '.':
		e.charsetTo = 2
		e.state = stateCharset
	case '+', '/':
		e.charsetTo = 3
		e.state = stateCharset
	case '%':
		e.charsetTo = -1
		e.state = stateCharset
	case '#':
		e.state = stateHash
	case '7':
		e.saveCursor()
		e.state = stateGround
	case '8':
		e.restoreCursor()
		e.state = stateGround
	case 'D':
		e.lineFeed()
		e.state = stateGround
	case 'E':
		e.buf.x = 0
		e.lineFeed()
		e.state = stateGround
	case 'M':
		e.reverseIndex()
		e.state = stateGround
	case 'H':
		e.setTab(e.buf.x)
		e.state = stateGround
	case 'c':
		e.reset()
		e.state = stateGround
	case '=':
		e.modes.AppKeypad = true
		e.state = stateGround
	case '>':
		e.modes.AppKeypad = false
		e.state = stateGround
	case '\\':
		e.state = stateGround
	default:
		if b == 0x18 || b == 0x1a {
			e.state = stateGround
			return
		}
		if b == 0x1b {
			return
		}
		if b < 0x20 {
			return // wait for the next byte? keep escape state minimal
		}
		e.state = stateGround
	}
}

func (e *Emulator) enterCSI() {
	e.csiPrefix = 0
	e.csiParams = e.csiParams[:0]
	e.csiInter = e.csiInter[:0]
	e.csiOverflow = false
}

func (e *Emulator) csiByte(b byte) {
	if b == 0x1b {
		e.state = stateEscape
		return
	}
	if b == 0x18 || b == 0x1a {
		e.state = stateGround
		return
	}
	if b < 0x20 {
		switch b {
		case 0x08, 0x09, 0x0a, 0x0d:
			e.control(b)
		}
		return
	}
	if b == 0x7f {
		return
	}
	if b >= 0x80 {
		return
	}
	if b >= 0x40 && b <= 0x7e {
		e.handleCSI(b)
		e.state = stateGround
		return
	}
	if b >= 0x20 && b <= 0x2f {
		if len(e.csiInter) < 8 {
			e.csiInter = append(e.csiInter, b)
		}
		return
	}
	// Parameter bytes 0x30-0x3f.
	if len(e.csiParams) == 0 && len(e.csiInter) == 0 && e.csiPrefix == 0 {
		switch b {
		case '<', '=', '>', '?':
			e.csiPrefix = b
			return
		}
	}
	if len(e.csiParams) >= maxCSI {
		e.csiOverflow = true
		return
	}
	e.csiParams = append(e.csiParams, b)
}

func (e *Emulator) oscByte(b byte) {
	if b == 0x07 {
		e.finishOSC()
		e.state = stateGround
		return
	}
	if b == 0x1b {
		e.state = stateOSCEsc
		return
	}
	if b == 0x18 || b == 0x1a {
		e.osc = e.osc[:0]
		e.state = stateGround
		return
	}
	if len(e.osc) < maxOSC {
		e.osc = append(e.osc, b)
	}
}

func (e *Emulator) finishOSC() {
	s := string(e.osc)
	e.osc = e.osc[:0]
	idx := strings.IndexByte(s, ';')
	if idx <= 0 {
		return
	}
	switch s[:idx] {
	case "0", "1", "2":
		title := vt.SafeString(s[idx+1:])
		if len(title) > 512 {
			title = title[:512]
		}
		e.title = title
	}
}

func parseParams(raw []byte) []int {
	out := make([]int, 0, 4)
	cur, have := 0, false
	const maxVal = 1 << 20
	for _, c := range raw {
		switch {
		case c >= '0' && c <= '9':
			have = true
			cur = cur*10 + int(c-'0')
			if cur > maxVal {
				cur = maxVal
			}
		case c == ';' || c == ':':
			out = append(out, cur)
			cur, have = 0, false
		}
	}
	if have || len(out) > 0 {
		out = append(out, cur)
	}
	return out
}

func p1(ps []int, i int) int {
	if i >= len(ps) || ps[i] <= 0 {
		return 1
	}
	return ps[i]
}

func p0(ps []int, i int) int {
	if i >= len(ps) {
		return 0
	}
	return ps[i]
}

func (e *Emulator) handleCSI(final byte) {
	ps := parseParams(e.csiParams)
	if e.csiOverflow {
		ps = nil
	}
	inter := len(e.csiInter) > 0 && e.csiInter[0] == '!'
	switch final {
	case '@': // ICH
		e.insertChars(min(p1(ps, 0), e.cols))
	case 'A': // CUU
		e.buf.y = max(0, e.buf.y-p1(ps, 0))
		e.buf.wrap = false
	case 'B', 'e': // CUD, VPR
		e.buf.y = min(e.rows-1, e.buf.y+p1(ps, 0))
		e.buf.wrap = false
	case 'C', 'a': // CUF, HPR
		e.buf.x = min(e.cols-1, e.buf.x+p1(ps, 0))
		e.buf.wrap = false
	case 'D': // CUB
		e.buf.x = max(0, e.buf.x-p1(ps, 0))
		e.buf.wrap = false
	case 'E': // CNL
		e.buf.x = 0
		e.buf.y = min(e.rows-1, e.buf.y+p1(ps, 0))
		e.buf.wrap = false
	case 'F': // CPL
		e.buf.x = 0
		e.buf.y = max(0, e.buf.y-p1(ps, 0))
		e.buf.wrap = false
	case 'G', '`': // CHA, HPA
		e.buf.x = min(max(p1(ps, 0)-1, 0), e.cols-1)
		e.buf.wrap = false
	case 'H', 'f': // CUP
		e.cup(p1(ps, 0), p1(ps, 1))
	case 'I': // CHT
		e.tabForward(min(p1(ps, 0), e.cols))
	case 'J': // ED
		e.eraseDisplay(p0(ps, 0))
	case 'K': // EL
		e.eraseLine(p0(ps, 0))
	case 'L': // IL
		e.insertLines(min(p1(ps, 0), e.rows))
	case 'M': // DL
		e.deleteLines(min(p1(ps, 0), e.rows))
	case 'P': // DCH
		e.deleteChars(min(p1(ps, 0), e.cols))
	case 'S': // SU
		e.scrollUp(min(p1(ps, 0), e.rows))
	case 'T': // SD
		e.scrollDown(min(p1(ps, 0), e.rows))
	case 'X': // ECH
		e.eraseChars(min(p1(ps, 0), e.cols))
	case 'Z': // CBT
		e.tabBack(min(p1(ps, 0), e.cols))
	case 'b': // REP
		if e.lastRune != 0 {
			n := min(p1(ps, 0), 4096)
			for i := 0; i < n; i++ {
				e.printRune(e.lastRune)
			}
		}
	case 'c': // DA
		switch e.csiPrefix {
		case 0:
			if len(ps) == 0 || ps[0] == 0 {
				e.reply = append(e.reply, "\x1b[?1;2c"...)
			}
		case '>':
			e.reply = append(e.reply, "\x1b[>0;95;0c"...)
		}
	case 'd': // VPA
		e.buf.y = min(max(p1(ps, 0)-1, 0), e.rows-1)
		e.buf.wrap = false
	case 'g': // TBC
		switch p0(ps, 0) {
		case 0:
			if e.buf.x >= 0 && e.buf.x < len(e.buf.tabs) {
				e.buf.tabs[e.buf.x] = false
			}
		case 3:
			for i := range e.buf.tabs {
				e.buf.tabs[i] = false
			}
		}
	case 'h':
		e.setModes(true, ps)
	case 'l':
		e.setModes(false, ps)
	case 'm':
		e.sgr(ps)
	case 'n': // DSR
		switch p0(ps, 0) {
		case 5:
			e.reply = append(e.reply, "\x1b[0n"...)
		case 6:
			e.reply = append(e.reply, "\x1b["...)
			e.reply = appendInt(e.reply, e.buf.y+1)
			e.reply = append(e.reply, ';')
			e.reply = appendInt(e.reply, e.buf.x+1)
			e.reply = append(e.reply, 'R')
		}
	case 'r': // DECSTBM
		top := p1(ps, 0) - 1
		bot := e.rows - 1
		if len(ps) >= 2 && ps[1] > 0 {
			bot = min(ps[1]-1, e.rows-1)
		}
		if top < 0 {
			top = 0
		}
		if bot >= e.rows {
			bot = e.rows - 1
		}
		if top < bot {
			e.buf.scrollTop, e.buf.scrollBot = top, bot
			e.cup(1, 1)
		} else {
			e.buf.scrollTop, e.buf.scrollBot = 0, e.rows-1
			e.cup(1, 1)
		}
	case 's':
		if e.csiPrefix == 0 && len(ps) == 0 {
			e.saveCursor()
		}
	case 'u':
		if e.csiPrefix == 0 && len(ps) == 0 {
			e.restoreCursor()
		}
	case 't': // XTWINOPS
		switch p0(ps, 0) {
		case 14:
			if e.cellPH > 0 && e.cellPW > 0 {
				e.reply = append(e.reply, "\x1b[4;"...)
				e.reply = appendInt(e.reply, e.cellPH*e.rows)
				e.reply = append(e.reply, ';')
				e.reply = appendInt(e.reply, e.cellPW*e.cols)
				e.reply = append(e.reply, 't')
			}
		case 16:
			if e.cellPH > 0 && e.cellPW > 0 {
				e.reply = append(e.reply, "\x1b[6;"...)
				e.reply = appendInt(e.reply, e.cellPH)
				e.reply = append(e.reply, ';')
				e.reply = appendInt(e.reply, e.cellPW)
				e.reply = append(e.reply, 't')
			}
		case 18:
			e.reply = append(e.reply, "\x1b[8;"...)
			e.reply = appendInt(e.reply, e.rows)
			e.reply = append(e.reply, ';')
			e.reply = appendInt(e.reply, e.cols)
			e.reply = append(e.reply, 't')
		}
	case 'q': // DECSCUSR / XTVERSION
		if e.csiPrefix == '>' && p0(ps, 0) == 0 {
			e.reply = append(e.reply, "\x1bP>|Ombrine\x1b\\"...)
		}
	case 'p': // DECSTR (CSI ! p)
		if inter {
			e.softReset()
		}
	}
}

func appendInt(b []byte, n int) []byte {
	if n == 0 {
		return append(b, '0')
	}
	var tmp [20]byte
	i := len(tmp)
	for n > 0 {
		i--
		tmp[i] = byte('0' + n%10)
		n /= 10
	}
	return append(b, tmp[i:]...)
}

func (e *Emulator) cup(row, col int) {
	b := e.buf
	if e.modes.Origin {
		row = b.scrollTop + row - 1
		row = min(max(row, b.scrollTop), b.scrollBot)
	} else {
		row -= 1
		row = min(max(row, 0), e.rows-1)
	}
	col -= 1
	col = min(max(col, 0), e.cols-1)
	b.y, b.x, b.wrap = row, col, false
}

func (e *Emulator) saveCursor() {
	b := e.buf
	b.savedX, b.savedY = b.x, b.y
	b.savedPen = e.pen
	b.savedValid = true
}

func (e *Emulator) restoreCursor() {
	b := e.buf
	if !b.savedValid {
		b.x, b.y, b.wrap = 0, 0, false
		return
	}
	b.x = min(max(b.savedX, 0), e.cols-1)
	b.y = min(max(b.savedY, 0), e.rows-1)
	e.pen = b.savedPen
	b.wrap = false
}

func (e *Emulator) setTab(x int) {
	if x >= 0 && x < len(e.buf.tabs) {
		e.buf.tabs[x] = true
	}
}

func (e *Emulator) tabForward(n int) {
	b := e.buf
	for ; n > 0; n-- {
		x := b.x + 1
		for x < e.cols && (x >= len(b.tabs) || !b.tabs[x]) {
			x++
		}
		if x >= e.cols {
			x = e.cols - 1
		}
		if x == b.x {
			break
		}
		b.x = x
	}
	b.wrap = false
}

func (e *Emulator) tabBack(n int) {
	b := e.buf
	for ; n > 0; n-- {
		x := b.x - 1
		for x > 0 && (x >= len(b.tabs) || !b.tabs[x]) {
			x--
		}
		if x < 0 {
			x = 0
		}
		if x == b.x {
			break
		}
		b.x = x
	}
	b.wrap = false
}

func (e *Emulator) blankBG() Cell {
	c := blankCell()
	c.BG = e.pen.BG
	return c
}

func (e *Emulator) fillRow(row []Cell, from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(row) {
		to = len(row)
	}
	blank := e.blankBG()
	for x := from; x < to; x++ {
		row[x] = blank
	}
}

func (e *Emulator) eraseDisplay(mode int) {
	b := e.buf
	switch mode {
	case 0:
		e.fillRow(b.cells[b.y], b.x, e.cols)
		for y := b.y + 1; y < e.rows; y++ {
			e.fillRow(b.cells[y], 0, e.cols)
		}
	case 1:
		for y := 0; y < b.y; y++ {
			e.fillRow(b.cells[y], 0, e.cols)
		}
		e.fillRow(b.cells[b.y], 0, b.x+1)
	case 2:
		for y := 0; y < e.rows; y++ {
			e.fillRow(b.cells[y], 0, e.cols)
		}
	case 3:
		e.history = nil
		e.histCells = 0
		e.viewOffset = 0
	}
	b.wrap = false
}

func (e *Emulator) eraseLine(mode int) {
	b := e.buf
	row := b.cells[b.y]
	switch mode {
	case 0:
		e.fillRow(row, b.x, e.cols)
	case 1:
		e.fillRow(row, 0, b.x+1)
	case 2:
		e.fillRow(row, 0, e.cols)
	}
	b.wrap = false
}

func (e *Emulator) eraseChars(n int) {
	b := e.buf
	e.fillRow(b.cells[b.y], b.x, min(b.x+n, e.cols))
}

func (e *Emulator) insertChars(n int) {
	b := e.buf
	if n <= 0 || n > e.cols-b.x {
		n = e.cols - b.x
	}
	if n <= 0 {
		return
	}
	row := b.cells[b.y]
	copy(row[b.x+n:], row[b.x:e.cols-n])
	e.fillRow(row, b.x, b.x+n)
	b.wrap = false
}

func (e *Emulator) deleteChars(n int) {
	b := e.buf
	if n <= 0 || n > e.cols-b.x {
		n = e.cols - b.x
	}
	if n <= 0 {
		return
	}
	row := b.cells[b.y]
	copy(row[b.x:], row[b.x+n:])
	e.fillRow(row, e.cols-n, e.cols)
	b.wrap = false
}

func (e *Emulator) insertLines(n int) {
	b := e.buf
	if b.y < b.scrollTop || b.y > b.scrollBot {
		return
	}
	if n <= 0 || n > b.scrollBot-b.y+1 {
		n = b.scrollBot - b.y + 1
	}
	for i := 0; i < n; i++ {
		e.deleteLineAt(b, b.scrollBot)
		for y := b.scrollBot; y > b.y; y-- {
			b.cells[y] = b.cells[y-1]
		}
		b.cells[b.y] = makeRow(e.cols)
		e.fillRow(b.cells[b.y], 0, e.cols)
	}
	b.wrap = false
}

// deleteLineAt is a helper to blank a line (not used for scrolling).
func (e *Emulator) deleteLineAt(b *screenBuf, y int) {
	if y >= 0 && y < e.rows {
		b.cells[y] = makeRow(e.cols)
		e.fillRow(b.cells[y], 0, e.cols)
	}
}

func (e *Emulator) deleteLines(n int) {
	b := e.buf
	if b.y < b.scrollTop || b.y > b.scrollBot {
		return
	}
	if n <= 0 || n > b.scrollBot-b.y+1 {
		n = b.scrollBot - b.y + 1
	}
	for i := 0; i < n; i++ {
		for y := b.y; y < b.scrollBot; y++ {
			b.cells[y] = b.cells[y+1]
		}
		b.cells[b.scrollBot] = makeRow(e.cols)
		e.fillRow(b.cells[b.scrollBot], 0, e.cols)
	}
	b.wrap = false
}

func (e *Emulator) scrollUp(n int) {
	if e.inAlt {
		e.scrollRegionUp(e.buf, n)
		return
	}
	e.scrollRegionUp(e.buf, n)
}

func (e *Emulator) scrollDown(n int) {
	e.scrollRegionDown(e.buf, n)
}

func (e *Emulator) scrollRegionUp(b *screenBuf, n int) {
	top, bot := b.scrollTop, b.scrollBot
	if top < 0 || bot >= e.rows || top >= bot || n <= 0 {
		return
	}
	if n > bot-top+1 {
		n = bot - top + 1
	}
	full := top == 0 && bot == e.rows-1 && b == e.main && !e.inAlt
	for i := 0; i < n; i++ {
		if full {
			e.pushHistory(b.cells[top])
		}
		copy(b.cells[top:bot], b.cells[top+1:bot+1])
		b.cells[bot] = makeRow(e.cols)
		e.fillRow(b.cells[bot], 0, e.cols)
	}
}

func (e *Emulator) scrollRegionDown(b *screenBuf, n int) {
	top, bot := b.scrollTop, b.scrollBot
	if top < 0 || bot >= e.rows || top >= bot || n <= 0 {
		return
	}
	if n > bot-top+1 {
		n = bot - top + 1
	}
	for i := 0; i < n; i++ {
		copy(b.cells[top+1:bot+1], b.cells[top:bot])
		b.cells[top] = makeRow(e.cols)
		e.fillRow(b.cells[top], 0, e.cols)
	}
}

func (e *Emulator) pushHistory(row []Cell) {
	if e.cols <= 0 {
		return
	}
	cp := make([]Cell, e.cols)
	copy(cp, row)
	e.history = append(e.history, cp)
	e.histCells += len(cp)
	if e.viewOffset > 0 {
		e.viewOffset++
	}
	e.trimHistoryLocked()
}

func (e *Emulator) trimHistoryLocked() {
	if e.cols <= 0 {
		return
	}
	overRows := len(e.history) - maxHistoryRows
	overCells := 0
	if e.histCells > maxHistoryCells {
		overCells = (e.histCells - maxHistoryCells + e.cols - 1) / e.cols
	}
	drop := max(overRows, overCells)
	if drop <= 0 {
		return
	}
	// Amortize trimming.
	drop = max(drop, min(len(e.history), maxHistoryRows/8))
	if drop > len(e.history) {
		drop = len(e.history)
	}
	copy(e.history, e.history[drop:])
	for i := len(e.history) - drop; i < len(e.history); i++ {
		e.history[i] = nil
	}
	e.history = e.history[:len(e.history)-drop]
	e.histCells -= drop * e.cols
	if e.histCells < 0 {
		e.histCells = 0
	}
	if e.viewOffset > 0 {
		e.viewOffset = max(0, e.viewOffset-drop)
	}
}

func (e *Emulator) lineFeed() {
	b := e.buf
	if b.y == b.scrollBot {
		e.scrollRegionUp(b, 1)
	} else if b.y < e.rows-1 {
		b.y++
	}
	b.wrap = false
	if e.modes.Newline {
		b.x = 0
	}
}

func (e *Emulator) reverseIndex() {
	b := e.buf
	if b.y == b.scrollTop {
		e.scrollRegionDown(b, 1)
	} else if b.y > 0 {
		b.y--
	}
	b.wrap = false
}

func (e *Emulator) printRune(r rune) {
	sr := vt.SafeRune(r)
	if sr == vt.Replacement && r != vt.Replacement {
		r = vt.Replacement
	} else {
		r = sr
	}
	w := vt.RuneWidth(r)
	if w == 0 {
		// Combining mark: attach to the preceding cell.
		b := e.buf
		row := b.cells[b.y]
		x := b.x
		if b.wrap {
			x = e.cols - 1
		} else {
			x--
		}
		for x >= 0 && row[x].W == 0 && x > 0 {
			x--
		}
		if x >= 0 && x < e.cols && row[x].W != 0 && row[x].R != 0 {
			if utf8.RuneCountInString(row[x].Comb) < 4 {
				row[x].Comb += string(r)
			}
		}
		return
	}
	if w > 2 {
		w = 1
	}
	e.lastRune = r
	b := e.buf
	if b.wrap && e.modes.AutoWrap {
		b.x = 0
		e.lineFeed()
		b.wrap = false
	}
	if w == 2 && b.x == e.cols-1 {
		if e.modes.AutoWrap {
			b.x = 0
			e.lineFeed()
			b.wrap = false
		} else {
			b.x = e.cols - 1
		}
	}
	if b.x >= e.cols {
		if e.modes.AutoWrap {
			b.x = 0
			e.lineFeed()
			b.wrap = false
		} else {
			b.x = e.cols - 1
		}
	}
	if e.modes.Insert {
		e.insertChars(w)
	}
	e.clearWideAt(b, b.x)
	if w == 2 && b.x+1 < e.cols {
		e.clearWideAt(b, b.x+1)
	}
	row := b.cells[b.y]
	c := Cell{R: r, W: uint8(w), FG: e.pen.FG, BG: e.pen.BG, Attr: e.pen.Attr}
	row[b.x] = c
	if w == 2 && b.x+1 < e.cols {
		row[b.x+1] = Cell{W: 0, FG: c.FG, BG: c.BG, Attr: c.Attr}
	}
	b.x += w
	if b.x >= e.cols {
		b.x = e.cols - 1
		b.wrap = true
	} else {
		b.wrap = false
	}
}

func (e *Emulator) clearWideAt(b *screenBuf, x int) {
	if x < 0 || x >= e.cols {
		return
	}
	row := b.cells[b.y]
	c := row[x]
	if c.W == 2 && x+1 < e.cols {
		row[x+1] = e.blankBG()
	} else if c.W == 0 && x > 0 {
		row[x-1] = e.blankBG()
	}
}

func (e *Emulator) setModes(set bool, ps []int) {
	if e.csiPrefix == '?' {
		for _, m := range ps {
			e.setPrivateMode(set, m)
		}
		return
	}
	for _, m := range ps {
		switch m {
		case 4:
			e.modes.Insert = set
		case 20:
			e.modes.Newline = set
		}
	}
}

func (e *Emulator) setPrivateMode(set bool, m int) {
	switch m {
	case 1:
		e.modes.AppCursor = set
	case 6:
		e.modes.Origin = set
		e.cup(1, 1)
	case 7:
		e.modes.AutoWrap = set
		if !set {
			e.buf.wrap = false
		}
	case 25:
		e.modes.CursorVisible = set
	case 47:
		e.setAlt(set, false, false)
	case 1047:
		e.setAlt(set, false, set)
	case 1048:
		if set {
			e.saveCursor()
		} else {
			e.restoreCursor()
		}
	case 1049:
		e.setAlt(set, true, true)
	case 9, 1001:
		if set {
			e.modes.MouseMode = 1000
		} else {
			e.modes.MouseMode = 0
		}
	case 1000, 1002, 1003:
		if set {
			e.modes.MouseMode = m
		} else if e.modes.MouseMode == m {
			e.modes.MouseMode = 0
		}
	case 1004:
		e.modes.FocusEvents = set
	case 1006:
		e.modes.MouseSGR = set
	case 2004:
		e.modes.BracketedPaste = set
	}
}

func (e *Emulator) clearBuf(b *screenBuf) {
	for y := range b.cells {
		e.fillRowPlain(b.cells[y])
	}
	b.x, b.y = 0, 0
	b.wrap = false
	b.scrollTop, b.scrollBot = 0, e.rows-1
	b.savedValid = false
}

func (e *Emulator) fillRowPlain(row []Cell) {
	blank := blankCell()
	for i := range row {
		row[i] = blank
	}
}

func (e *Emulator) setAlt(on, saveRestore, clearOnEnter bool) {
	if on == e.inAlt {
		return
	}
	if on {
		if saveRestore {
			e.saveCursor()
		}
		e.inAlt = true
		e.buf = e.alt
		if clearOnEnter {
			e.clearBuf(e.alt)
		}
		e.buf.wrap = false
		e.viewOffset = 0
	} else {
		e.inAlt = false
		e.buf = e.main
		if saveRestore {
			e.restoreCursor()
		}
	}
	e.modes.AltScreen = e.inAlt
}

func (e *Emulator) sgr(ps []int) {
	if len(ps) == 0 {
		ps = []int{0}
	}
	for i := 0; i < len(ps); i++ {
		p := ps[i]
		switch {
		case p == 0:
			e.pen.Attr, e.pen.FG, e.pen.BG = 0, vt.Default, vt.Default
		case p == 1:
			e.pen.Attr |= AttrBold
		case p == 2:
			e.pen.Attr |= AttrDim
		case p == 3:
			e.pen.Attr |= AttrItalic
		case p == 4:
			e.pen.Attr |= AttrUnderline
		case p == 7:
			e.pen.Attr |= AttrReverse
		case p == 9:
			e.pen.Attr |= AttrStrike
		case p == 21:
			e.pen.Attr &^= AttrBold
		case p == 22:
			e.pen.Attr &^= AttrBold | AttrDim
		case p == 23:
			e.pen.Attr &^= AttrItalic
		case p == 24:
			e.pen.Attr &^= AttrUnderline
		case p == 27:
			e.pen.Attr &^= AttrReverse
		case p == 29:
			e.pen.Attr &^= AttrStrike
		case p >= 30 && p <= 37:
			e.pen.FG = vt.Indexed(uint8(p - 30))
		case p == 38:
			if c, n, ok := e.extColor(ps, i); ok {
				e.pen.FG = c
				i = n
			}
		case p == 39:
			e.pen.FG = vt.Default
		case p >= 40 && p <= 47:
			e.pen.BG = vt.Indexed(uint8(p - 40))
		case p == 48:
			if c, n, ok := e.extColor(ps, i); ok {
				e.pen.BG = c
				i = n
			}
		case p == 49:
			e.pen.BG = vt.Default
		case p >= 90 && p <= 97:
			e.pen.FG = vt.Indexed(uint8(p - 90 + 8))
		case p >= 100 && p <= 107:
			e.pen.BG = vt.Indexed(uint8(p - 100 + 8))
		}
	}
	e.pen.Attr &= attrMask
}

func (e *Emulator) extColor(ps []int, i int) (vt.Color, int, bool) {
	if i+1 >= len(ps) {
		return vt.Default, i, false
	}
	switch ps[i+1] {
	case 5:
		if i+2 < len(ps) {
			idx := uint8(min(max(ps[i+2], 0), 255))
			return vt.Indexed(idx), i + 2, true
		}
	case 2:
		if i+4 < len(ps) {
			r := uint8(min(max(ps[i+2], 0), 255))
			g := uint8(min(max(ps[i+3], 0), 255))
			b := uint8(min(max(ps[i+4], 0), 255))
			return vt.RGB(r, g, b), i + 4, true
		}
	}
	return vt.Default, i, false
}

func (e *Emulator) reset() {
	e.pen = Cell{}
	e.modes = Modes{AutoWrap: true, CursorVisible: true}
	e.inAlt = false
	e.buf = e.main
	e.charset = [4]byte{'B', 'B', 'B', 'B'}
	e.gl = 0
	e.history = nil
	e.histCells = 0
	e.viewOffset = 0
	e.utf8n, e.utf8want = 0, 0
	e.clearBuf(e.main)
	e.clearBuf(e.alt)
	e.state = stateGround
	e.lastRune = 0
}

func (e *Emulator) softReset() {
	e.pen = Cell{}
	e.modes.Insert = false
	e.modes.Origin = false
	e.modes.AutoWrap = true
	e.modes.AppCursor = false
	e.modes.CursorVisible = true
	e.buf.scrollTop, e.buf.scrollBot = 0, e.rows-1
	e.buf.x, e.buf.y, e.buf.wrap = 0, 0, false
}

// Snapshot returns a copy of the visible screen.
func (e *Emulator) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Snapshot{Cols: e.cols, Rows: e.rows, Title: e.title, History: len(e.history)}
	hist := e.history
	off := e.viewOffset
	if e.inAlt {
		hist = nil
		off = 0
	}
	if off > len(hist) {
		off = len(hist)
	}
	if off < 0 {
		off = 0
	}
	s.ViewOffset = off
	top := len(hist) - off
	s.Cells = make([][]Cell, e.rows)
	for vy := 0; vy < e.rows; vy++ {
		idx := top + vy
		row := make([]Cell, e.cols)
		var src []Cell
		switch {
		case idx < len(hist):
			src = hist[idx]
		case idx-len(hist) < e.rows:
			src = e.buf.cells[idx-len(hist)]
		}
		if src != nil {
			copy(row, src)
		} else {
			for i := range row {
				row[i] = blankCell()
			}
		}
		for x := range row {
			if row[x].W == 0 {
				continue
			}
			if row[x].R == 0 {
				row[x] = blankCell()
				continue
			}
			row[x].W = uint8(vt.RuneWidth(vt.SafeRune(row[x].R)))
			if row[x].W == 0 {
				row[x].W = 1
			}
		}
		s.Cells[vy] = row
	}
	cy := e.buf.y + off
	if !e.inAlt && cy >= 0 && cy < e.rows {
		s.CursorOnScreen = true
		s.CursorY, s.CursorX = cy, e.buf.x
		s.CursorVisible = e.modes.CursorVisible
	} else if e.inAlt && e.buf.y >= 0 && e.buf.y < e.rows {
		s.CursorOnScreen = true
		s.CursorY, s.CursorX = e.buf.y, e.buf.x
		s.CursorVisible = e.modes.CursorVisible
	}
	s.LastRow = e.buf.y
	return s
}
