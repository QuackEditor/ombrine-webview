package ui

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"browser/engine"
	"browser/gfx"
	"browser/gfx/text"
	"browser/internal/geom"
	"browser/internal/i18n"
	"browser/platform"
	"browser/terminal"
	"browser/tui/vt"
)

// terminalURL is the address of the built-in terminal tab.
const terminalURL = "about:terminal"

// terminalPage is a tab's terminal: a PTY shell rendered as a character
// grid. It embeds a hidden about:blank engine page so it satisfies the Page
// interface; every method that matters for display or input is overridden
// here. This is an experiment: it deliberately allows the browser to run a
// shell, which the normal architecture forbids (see CLAUDE.md).
type terminalPage struct {
	*engine.Page

	term *terminal.Session
	emu  *terminal.Emulator
	clip platform.Clipboard

	fonts          *text.FontDB
	faceNormal     text.Face
	faceBold       text.Face
	faceItalic     text.Face
	faceBoldItalic text.Face

	zoom          float64
	width, height int
	cols, rows    int
	fontSize      float64
	cellW, cellH  float64
	ascent        float64

	mu        sync.Mutex
	frame     *image.RGBA
	dirty     bool
	closed    bool
	closeOnce sync.Once

	onUpdate func()
	onTitle  func(string)
	navigate func(rawURL, initiator string)

	mouseLast int // last SGR mouse button for releases

	// Selection in viewport cell coordinates.
	selAnchorX, selAnchorY int
	selX, selY             int
	selActive, selDrag     bool
}

func terminalPageOf(t *tab) *terminalPage {
	if t == nil {
		return nil
	}
	tp, _ := t.page.(*terminalPage)
	return tp
}

// newTerminalPage builds the page and starts the shell for tab t. t must
// already be attached to its Browser (t.x.host set) for title/frame posts.
func (b *Browser) newTerminalPage(t *tab) *terminalPage {
	zoom := t.zoom
	if zoom <= 0 {
		zoom = 1
	}
	w, h := b.pageSize()
	p := &terminalPage{
		fonts: b.fonts, zoom: zoom, width: w, height: h, clip: b.clip,
	}
	p.initFonts()
	p.computeMetrics()
	cols, rows := p.gridSize(p.width, p.height)
	p.cols, p.rows = cols, rows
	emu := terminal.New(cols, rows)
	p.emu = emu
	emu.SetCellPixels(int(math.Round(p.cellW)), int(math.Round(p.cellH)))

	p.onUpdate = func() {
		t.postUser(func(b *Browser) {
			if b.cur() == t {
				b.dirtyPg = true
			}
		})
	}
	p.onTitle = func(s string) {
		s = strings.TrimSpace(clipRunes(s, maxTitleDisplay))
		t.postUser(func(b *Browser) {
			if s == "" {
				s = i18n.T("terminal.title", "Terminal")
			}
			if t.title != s {
				t.title = s
				b.dirtyCh = true
			}
		})
	}
	p.navigate = func(rawURL, initiator string) {
		b.terminalNavigate(t, p, rawURL, initiator)
	}

	// Hidden engine page behind the Page interface (about:blank).
	embedded := engine.NewPage(engine.Config{
		Width: max(w, 1), Height: max(h, 1), DPR: zoom, DisplayScale: b.cfg.DPR,
		Fonts: b.fonts, PrefersDark: b.pagesPreferDark(), ScriptingEnabled: false,
	})
	p.Page = embedded

	onOutput := func() {
		p.mu.Lock()
		p.dirty = true
		p.mu.Unlock()
		if p.onUpdate != nil {
			p.onUpdate()
		}
	}
	sess, err := terminal.Start(emu, terminal.Config{OnOutput: onOutput, OnTitle: p.onTitle})
	if err != nil {
		msg := fmt.Sprintf("terminal: could not start shell: %v\r\n", err)
		_ = emu.Feed([]byte(strings.ReplaceAll(msg, "\n", "\r\n")))
		p.dirty = true
	} else {
		p.term = sess
	}
	return p
}

func (p *terminalPage) initFonts() {
	if p.fonts == nil {
		p.fonts = text.NewFontDB()
	}
	p.faceNormal = p.fonts.Match([]string{"monospace"}, 400, text.StyleNormal, 100)
	p.faceBold = p.fonts.Match([]string{"monospace"}, 700, text.StyleNormal, 100)
	p.faceItalic = p.fonts.Match([]string{"monospace"}, 400, text.StyleItalic, 100)
	p.faceBoldItalic = p.fonts.Match([]string{"monospace"}, 700, text.StyleItalic, 100)
	if p.faceNormal == nil {
		p.faceNormal = p.fonts.Match([]string{"sans-serif"}, 400, text.StyleNormal, 100)
	}
	if p.faceBold == nil {
		p.faceBold = p.faceNormal
	}
	if p.faceItalic == nil {
		p.faceItalic = p.faceNormal
	}
	if p.faceBoldItalic == nil {
		p.faceBoldItalic = p.faceBold
	}
}

func (p *terminalPage) computeMetrics() {
	zoom := min(max(p.zoom, 0.25), 5)
	p.fontSize = 14 * zoom
	adv := text.Measure(p.faceNormal, p.fontSize, "M", text.ShapeOptions{})
	if !(adv > 0) {
		adv = p.fontSize * 0.6
	}
	p.cellW = math.Max(1, math.Ceil(adv))
	m := text.MetricsAt(p.faceNormal, p.fontSize)
	line := m.Ascent + m.Descent + m.LineGap
	if !(line > 0) || line < p.fontSize {
		line = p.fontSize * 1.3
	}
	p.cellH = math.Max(1, math.Ceil(line))
	p.ascent = m.Ascent + (p.cellH-(m.Ascent+m.Descent))/2
}

func (p *terminalPage) gridSize(w, h int) (int, int) {
	if p.cellW <= 0 || p.cellH <= 0 {
		return 80, 24
	}
	cols := int(float64(max(w, 1)) / p.cellW)
	rows := int(float64(max(h, 1)) / p.cellH)
	if cols < 2 {
		cols = 2
	}
	if rows < 1 {
		rows = 1
	}
	if cols > terminal.MaxCols {
		cols = terminal.MaxCols
	}
	if rows > terminal.MaxRows {
		rows = terminal.MaxRows
	}
	return cols, rows
}

// layoutNoLock recomputes cell metrics and tells the child the new size.
// p.mu must be held.
func (p *terminalPage) layoutNoLock() {
	p.computeMetrics()
	cols, rows := p.gridSize(p.width, p.height)
	p.cols, p.rows = cols, rows
	p.emu.SetCellPixels(int(math.Round(p.cellW)), int(math.Round(p.cellH)))
	if p.term != nil {
		_ = p.term.Resize(cols, rows)
	} else {
		p.emu.Resize(cols, rows)
	}
	p.frame = nil
	p.dirty = true
}

func (p *terminalPage) touch() {
	p.mu.Lock()
	p.dirty = true
	p.mu.Unlock()
	if p.onUpdate != nil {
		p.onUpdate()
	}
}

// --- Page overrides ---

func (p *terminalPage) ReadFrame(fn func(img *image.RGBA, changed image.Rectangle)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frame == nil || p.dirty {
		p.renderLocked()
	}
	if p.frame == nil {
		fn(nil, image.Rectangle{})
		return
	}
	fn(p.frame, p.frame.Rect)
}

func (p *terminalPage) SendInput(ev platform.Event) {
	switch e := ev.(type) {
	case platform.ResizeEvent:
		if e.W <= 0 || e.H <= 0 {
			return
		}
		p.mu.Lock()
		if p.width != e.W || p.height != e.H {
			p.width, p.height = e.W, e.H
			p.layoutNoLock()
		}
		p.mu.Unlock()
		p.touch()
	case platform.KeyEvent:
		p.keyEvent(e)
	case platform.MouseEvent:
		p.mouseEvent(e)
	case platform.WheelEvent:
		p.wheelEvent(e)
	case platform.FocusEvent:
		if p.emu != nil {
			if m := p.emu.Modes(); m.FocusEvents && p.term != nil {
				if e.Focused {
					_, _ = p.term.Write([]byte("\x1b[I"))
				} else {
					_, _ = p.term.Write([]byte("\x1b[O"))
				}
			}
		}
	}
}

func (p *terminalPage) Navigate(u string) {
	if p.navigate != nil {
		p.navigate(u, "")
	}
}

func (p *terminalPage) NavigateFrom(rawURL, initiator string) {
	if p.navigate != nil {
		p.navigate(rawURL, initiator)
	}
}

func (p *terminalPage) NavigateNewTab(r engine.NewTabRequest) {
	if p.navigate != nil {
		p.navigate(r.URL, "")
	}
}

func (p *terminalPage) NavigateRestore(rawURL string, scrollX, scrollY float64) {
	if p.navigate != nil {
		p.navigate(rawURL, "")
	}
}

func (p *terminalPage) Back()    {}
func (p *terminalPage) Forward() {}
func (p *terminalPage) Reload()  {}
func (p *terminalPage) Stop()    {}

func (p *terminalPage) ConfirmClose(done func(ok bool)) {
	if done != nil {
		done(true)
	}
}

func (p *terminalPage) MayPromptOnClose() bool { return false }

func (p *terminalPage) Close() {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		if p.term != nil {
			_ = p.term.Close()
		}
		if p.Page != nil {
			p.Page.Close()
		}
	})
}

func (p *terminalPage) SetZoom(zoom float64) {
	if !(zoom > 0) {
		return
	}
	zoom = min(max(zoom, 0.25), 5)
	p.mu.Lock()
	p.zoom = zoom
	p.layoutNoLock()
	p.mu.Unlock()
	p.touch()
}

func (p *terminalPage) SetDisplayScale(float64) {}

func (p *terminalPage) SendZoomWheel(e platform.WheelEvent, done func(canceled bool)) {
	if done != nil {
		done(false)
	}
}

func (p *terminalPage) MemoryWeight() int64 {
	p.mu.Lock()
	n := p.cols * p.rows
	p.mu.Unlock()
	return int64(n*64) + 1<<20
}

// --- navigation away ---

func (b *Browser) terminalNavigate(t *tab, tp *terminalPage, rawURL, initiator string) {
	if t == nil || !b.hasTab(t) || t.page != Page(tp) {
		return
	}
	if rawURL == "" || rawURL == terminalURL {
		return
	}
	p := b.newTabPage(t)
	t.page = p
	b.closePage(tp, nil)
	t.title = ""
	t.loading = true
	t.status = ""
	t.back, t.fwd = false, false
	t.x.sess, t.x.sessIdx = nil, -1
	b.clearTabReloadBars(t)
	b.mediaTabGone(t)
	b.syncMute(t)
	if initiator != "" {
		p.NavigateFrom(rawURL, initiator)
	} else {
		p.Navigate(rawURL)
	}
	if b.cur() == t {
		b.dirtyCh, b.dirtyPg = true, true
	}
}

// replaceWithTerminal swaps tab t's current page for a terminal.
func (b *Browser) replaceWithTerminal(t *tab) {
	if t == nil {
		return
	}
	if terminalPageOf(t) != nil {
		return
	}
	old := t.page
	b.answerDialog(t, engine.DialogResult{Abort: true})
	b.closePrint(t)
	t.x.pageGen.Add(1)
	tp := b.newTerminalPage(t)
	t.page = tp
	if old != nil {
		b.closePage(old, nil)
	}
	t.title = i18n.T("terminal.title", "Terminal")
	t.url = terminalURL
	t.loading = false
	t.status = ""
	t.back, t.fwd = false, false
	t.x.sess, t.x.sessIdx = nil, -1
	t.x.disc = nil
	b.clearTabReloadBars(t)
	b.mediaTabGone(t)
	b.applyURL(t, terminalURL)
	if b.cur() == t {
		b.addrFocus = false
		b.dirtyCh, b.dirtyPg = true, true
		b.resizePage()
	}
	b.tx.ovDirty = true
}

func (b *Browser) showTerminal(t *tab) {
	if t == nil {
		return
	}
	if terminalPageOf(t) != nil {
		b.setAddrOptimistic(t, terminalURL)
		if b.cur() == t {
			b.dirtyCh = true
		}
		return
	}
	b.setAddrOptimistic(t, terminalURL)
	b.replaceWithTerminal(t)
}

// openTerminal opens about:terminal in a blank/internal tab or a new tab.
func (b *Browser) openTerminal() {
	c := b.cur()
	var t *tab
	if c != nil && !c.htmlPreview && c.ai == nil && !c.loading && terminalPageOf(c) == nil && (isNewTabURL(c.url) || strings.HasPrefix(c.url, "about:")) {
		t = c
	} else {
		if b.curPrivate() {
			b.withPrivateTab(func() { t = b.newTab("") })
		} else {
			t = b.newTab("")
		}
		if t == nil {
			return
		}
	}
	b.blurAddress()
	b.showTerminal(t)
}

// --- keyboard ---

func (p *terminalPage) keyEvent(ev platform.KeyEvent) {
	if !ev.Down {
		return
	}
	if p.handleClipboardKey(ev) {
		return
	}
	if p.emu == nil || p.term == nil {
		return
	}
	key := strings.ToLower(ev.Key)
	ctrlShift := ev.Mods.Ctrl() && ev.Mods.Shift() && !ev.Mods.Alt()
	accel := accelMods(ev.Mods)
	// Copy/paste conventions. Copy without a selection consumes the key
	// rather than sending ^C.
	if ctrlShift && key == "c" || runtime.GOOS == "darwin" && accel && !ev.Mods.Shift() && key == "c" {
		p.copySelection()
		return
	}
	data := encodeTerminalKey(ev, p.emu.Modes())
	if len(data) == 0 {
		return
	}
	p.clearSelection()
	p.emu.ResetView()
	_, _ = p.term.Write(data)
}

func (p *terminalPage) handleClipboardKey(ev platform.KeyEvent) bool {
	key := strings.ToLower(ev.Key)
	ctrlShift := ev.Mods.Ctrl() && ev.Mods.Shift() && !ev.Mods.Alt()
	accel := accelMods(ev.Mods)
	shiftIns := ev.Key == "Insert" && ev.Mods.Shift() && !ev.Mods.Ctrl() && !ev.Mods.Alt()
	paste := ctrlShift && key == "v" || runtime.GOOS == "darwin" && accel && !ev.Mods.Shift() && key == "v" || shiftIns
	if !paste || p.clip == nil || p.term == nil {
		return false
	}
	if s, err := p.clip.ReadClipboard(); err == nil && s != "" {
		p.paste(s)
	}
	return true
}

func (p *terminalPage) paste(text string) {
	if p.term == nil || p.emu == nil || text == "" {
		return
	}
	data := encodeTerminalPaste(text, p.emu.Modes().BracketedPaste)
	if len(data) == 0 {
		return
	}
	p.clearSelection()
	p.emu.ResetView()
	_, _ = p.term.Write(data)
}

func encodeTerminalPaste(text string, bracketed bool) []byte {
	const maxPaste = 1 << 20
	if len(text) > maxPaste {
		text = text[:maxPaste]
	}
	text = strings.ReplaceAll(text, "\r\n", "\r")
	// Clipboard controls must never act as terminal input, including
	// escape sequences that can end a bracketed paste early.
	text = strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n':
			if bracketed {
				return '\r'
			}
			return ' '
		case '\t':
			if bracketed {
				return r
			}
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	if text == "" || !bracketed {
		return []byte(text)
	}
	return []byte("\x1b[200~" + text + "\x1b[201~")
}

func terminalReservedKey(e platform.KeyEvent) bool {
	accel := accelMods(e.Mods)
	shift := e.Mods.Shift()
	key := strings.ToLower(e.Key)
	switch {
	case e.Mods.Ctrl() && e.Key == "Tab":
		return true // Ctrl+Tab / Ctrl+Shift+Tab switch browser tabs
	case accel && shift && !e.Mods.Alt() && (key == "w" || key == "t" || key == "q"):
		return true // close tab, reopen closed tab, quit
	case accel && e.Mods.Alt() && !shift && key == "t":
		return true // New terminal
	case e.Key == "F11" || e.Key == "F12":
		return true
	case runtime.GOOS == "darwin" && e.Mods.Meta() && !e.Mods.Ctrl() && key == "l":
		return true
	case runtime.GOOS != "darwin" && e.Mods.Alt() && !e.Mods.Ctrl() && !e.Mods.Meta() && !shift && key == "d":
		return true // focus the address bar
	}
	return false
}

func encodeTerminalKey(ev platform.KeyEvent, m terminal.Modes) []byte {
	if !ev.Down {
		return nil
	}
	// Modifier and dead/compose keys arrive as KeyEvents too; they must
	// never be mistaken for the letter in their name ("Control" is not
	// Ctrl+C).
	switch ev.Key {
	case "Shift", "Control", "Alt", "Meta", "AltGraph", "CapsLock", "NumLock",
		"Fn", "FnLock", "Hyper", "Super", "OS", "Symbol", "SymbolLock",
		"Dead", "Process", "Compose":
		return nil
	}
	mods := 1
	if ev.Mods.Shift() {
		mods += 1
	}
	if ev.Mods.Alt() {
		mods += 2
	}
	if ev.Mods.Ctrl() {
		mods += 4
	}
	alt := ev.Mods.Alt() && ev.Mods&platform.ModAltGraph == 0
	ctrl := ev.Mods.Ctrl()
	shift := ev.Mods.Shift()
	meta := ev.Mods.Meta()
	if meta && runtime.GOOS != "darwin" {
		meta = false
	}
	if meta && runtime.GOOS == "darwin" {
		// Command combinations are browser shortcuts, not terminal input.
		return nil
	}
	prefixAlt := func(b []byte) []byte {
		if alt && len(b) > 0 {
			return append([]byte{0x1b}, b...)
		}
		return b
	}
	csiMod := func(code string) []byte {
		if mods == 1 {
			return []byte(code)
		}
		// code is "ESC[...<final>" or "ESC[...~"
		if strings.HasSuffix(code, "~") {
			return []byte(fmt.Sprintf("\x1b[%s;%d~", strings.TrimSuffix(strings.TrimPrefix(code, "\x1b["), "~"), mods))
		}
		final := code[len(code)-1]
		return []byte(fmt.Sprintf("\x1b[%s;%d%c", strings.TrimPrefix(code[:len(code)-1], "\x1b["), mods, final))
	}
	switch ev.Key {
	case "Enter":
		return prefixAlt([]byte("\r"))
	case "Tab":
		if shift {
			return prefixAlt([]byte("\x1b[Z"))
		}
		return prefixAlt([]byte("\t"))
	case "Backspace":
		if ctrl {
			return prefixAlt([]byte{0x08})
		}
		return prefixAlt([]byte{0x7f})
	case "Escape":
		return prefixAlt([]byte{0x1b})
	case "ArrowUp", "ArrowDown", "ArrowRight", "ArrowLeft":
		final := map[string]string{"ArrowUp": "A", "ArrowDown": "B", "ArrowRight": "C", "ArrowLeft": "D"}[ev.Key]
		if mods == 1 && m.AppCursor {
			return []byte("\x1bO" + final)
		}
		if mods == 1 {
			return []byte("\x1b[" + final)
		}
		return []byte(fmt.Sprintf("\x1b[1;%d%s", mods, final))
	case "Home", "End":
		final := "H"
		if ev.Key == "End" {
			final = "F"
		}
		if mods == 1 && m.AppCursor {
			return []byte("\x1bO" + final)
		}
		if mods == 1 {
			return []byte("\x1b[" + final)
		}
		return []byte(fmt.Sprintf("\x1b[1;%d%s", mods, final))
	case "Insert", "Delete", "PageUp", "PageDown":
		code := map[string]string{"Insert": "\x1b[2~", "Delete": "\x1b[3~", "PageUp": "\x1b[5~", "PageDown": "\x1b[6~"}[ev.Key]
		return prefixAlt(csiMod(code))
	case "F1", "F2", "F3", "F4":
		code := map[string]string{"F1": "\x1bOP", "F2": "\x1bOQ", "F3": "\x1bOR", "F4": "\x1bOS"}[ev.Key]
		if mods == 1 {
			return []byte(code)
		}
		final := code[len(code)-1]
		return []byte(fmt.Sprintf("\x1b[1;%d%c", mods, final))
	case "F5", "F6", "F7", "F8", "F9", "F10", "F11", "F12":
		num := map[string]string{"F5": "15", "F6": "17", "F7": "18", "F8": "19", "F9": "20", "F10": "21", "F11": "23", "F12": "24"}[ev.Key]
		if mods == 1 {
			return []byte("\x1b[" + num + "~")
		}
		return []byte(fmt.Sprintf("\x1b[%s;%d~", num, mods))
	case "Space":
		if ctrl {
			return prefixAlt([]byte{0})
		}
		return prefixAlt([]byte(" "))
	}
	if ctrl {
		r := firstRune(ev.Key)
		if r == 0 {
			r = firstRune(ev.Text)
		}
		if r != 0 {
			lr := r
			if lr >= 'A' && lr <= 'Z' {
				lr += 'a' - 'A'
			}
			var b byte
			ok := true
			switch {
			case lr >= 'a' && lr <= 'z':
				b = byte(lr - 'a' + 1)
			case r == ' ' || r == '2' || r == '@':
				b = 0
			case r == '[' || r == '3':
				b = 27
			case r == '\\' || r == '4':
				b = 28
			case r == ']' || r == '5':
				b = 29
			case r == '^' || r == '6':
				b = 30
			case r == '_' || r == '-' || r == '7' || r == '/':
				b = 31
			case r == '?' || r == '8':
				b = 127
			default:
				ok = false
			}
			if ok {
				return prefixAlt([]byte{b})
			}
		}
		return nil
	}
	if ev.Text != "" && !meta {
		return prefixAlt([]byte(ev.Text))
	}
	if r := firstRune(ev.Key); r != 0 && r >= 0x20 && r != 0x7f {
		if alt {
			return prefixAlt([]byte(string(r)))
		}
		if utf8.ValidRune(r) {
			return []byte(string(r))
		}
	}
	return nil
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return 0
	}
	return r
}

// --- mouse ---

func (p *terminalPage) cellAt(x, y int) (col, row int) {
	if p.cellW <= 0 || p.cellH <= 0 {
		return 1, 1
	}
	col = int(float64(x)/p.cellW) + 1
	row = int(float64(y)/p.cellH) + 1
	if col < 1 {
		col = 1
	}
	if row < 1 {
		row = 1
	}
	if col > p.cols {
		col = p.cols
	}
	if row > p.rows {
		row = p.rows
	}
	return col, row
}

func mouseModBits(mods platform.Mods) int {
	b := 0
	if mods.Shift() {
		b |= 4
	}
	if mods.Alt() {
		b |= 8
	}
	if mods.Ctrl() {
		b |= 16
	}
	return b
}

func (p *terminalPage) sendMouse(button int, col, row int, release bool, m terminal.Modes) bool {
	if p.term == nil {
		return false
	}
	if col > 223 {
		col = 223
	}
	if row > 223 {
		row = 223
	}
	var seq string
	if m.MouseSGR {
		final := byte('M')
		if release {
			final = 'm'
		}
		seq = fmt.Sprintf("\x1b[<%d;%d;%d%c", button, col, row, final)
	} else {
		if release {
			button = 3
		}
		seq = string([]byte{0x1b, '[', 'M', byte(32 + button), byte(32 + col), byte(32 + row)})
	}
	_, err := p.term.Write([]byte(seq))
	return err == nil
}

func (p *terminalPage) mouseEvent(ev platform.MouseEvent) {
	if p.emu == nil || p.term == nil {
		return
	}
	m := p.emu.Modes()
	col, row := p.cellAt(ev.X, ev.Y)
	if m.MouseMode == 0 || ev.Mods.Shift() {
		switch ev.Kind {
		case platform.MouseDown:
			if ev.Button == platform.ButtonLeft {
				p.mu.Lock()
				p.selAnchorX, p.selAnchorY, p.selX, p.selY = col, row, col, row
				p.selActive, p.selDrag = true, true
				p.mu.Unlock()
				p.touch()
				return
			}
			if m.MouseMode == 0 && ev.Button == platform.ButtonMiddle && p.clip != nil {
				if s, err := p.clip.ReadClipboard(); err == nil && s != "" {
					p.paste(s)
				}
			}
		case platform.MouseMove:
			if p.selDrag {
				p.mu.Lock()
				p.selX, p.selY = col, row
				p.mu.Unlock()
				p.touch()
			}
		case platform.MouseUp:
			if p.selDrag {
				p.mu.Lock()
				p.selX, p.selY = col, row
				p.selDrag = false
				p.mu.Unlock()
				p.touch()
			}
		}
		return
	}
	mods := mouseModBits(ev.Mods)
	if ev.Kind == platform.MouseDown {
		b := ev.Button
		if b < 0 || b > 2 {
			return
		}
		p.mouseLast = b
		p.sendMouse(b+mods, col, row, false, m)
		return
	}
	if ev.Kind == platform.MouseUp {
		b := ev.Button
		if b < 0 || b > 2 {
			b = p.mouseLast
		}
		p.sendMouse(b+mods, col, row, true, m)
		return
	}
	if ev.Kind != platform.MouseMove {
		return
	}
	if m.MouseMode == 1000 {
		return
	}
	if m.MouseMode == 1002 && ev.Buttons == 0 {
		return
	}
	b := 3
	switch {
	case ev.Buttons&platform.ButtonsLeft != 0:
		b = 0
	case ev.Buttons&platform.ButtonsMiddle != 0:
		b = 1
	case ev.Buttons&platform.ButtonsRight != 0:
		b = 2
	}
	p.sendMouse(b+32+mods, col, row, false, m)
}

func (p *terminalPage) wheelEvent(ev platform.WheelEvent) {
	if p.emu == nil {
		return
	}
	m := p.emu.Modes()
	if m.MouseMode != 0 && p.term != nil && ev.DY != 0 {
		col, row := p.cellAt(ev.X, ev.Y)
		btn := 64
		if ev.DY > 0 {
			btn = 65
		}
		if ev.Mods.Ctrl() {
			// leave Ctrl+wheel to the browser zoom path
			return
		}
		p.sendMouse(btn+mouseModBits(ev.Mods), col, row, false, m)
		return
	}
	dy := ev.DY
	switch ev.DeltaMode {
	case platform.DeltaLine:
		dy *= p.cellH
	case platform.DeltaPage:
		dy *= p.cellH * float64(max(p.rows-1, 1))
	}
	lines := int(math.Round(dy / math.Max(p.cellH, 1)))
	if lines == 0 && dy != 0 {
		if dy < 0 {
			lines = -1
		} else {
			lines = 1
		}
	}
	if p.emu.ScrollBy(-lines) {
		p.clearSelection()
		p.touch()
	}
}

func (p *terminalPage) clearSelection() {
	p.mu.Lock()
	p.selActive, p.selDrag = false, false
	p.mu.Unlock()
}

func (p *terminalPage) selectionBounds() (x0, y0, x1, y1 int, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.selectionBoundsLocked()
}

func (p *terminalPage) selectionBoundsLocked() (x0, y0, x1, y1 int, ok bool) {
	if !p.selActive {
		return 0, 0, 0, 0, false
	}
	x0, y0, x1, y1 = p.selAnchorX, p.selAnchorY, p.selX, p.selY
	if y0 > y1 || (y0 == y1 && x0 > x1) {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	return x0, y0, x1, y1, true
}

// selectionText returns the selected cells as plain text (one line per
// screen row, trailing blanks trimmed).
func (p *terminalPage) selectionText() string {
	x0, y0, x1, y1, ok := p.selectionBounds()
	if !ok || p.emu == nil {
		return ""
	}
	snap := p.emu.Snapshot()
	if len(snap.Cells) == 0 {
		return ""
	}
	y0 = min(max(y0, 0), len(snap.Cells)-1)
	y1 = min(max(y1, 0), len(snap.Cells)-1)
	var b strings.Builder
	for y := y0; y <= y1; y++ {
		row := snap.Cells[y]
		xa, xb := 0, len(row)-1
		if y == y0 {
			xa = x0
		}
		if y == y1 {
			xb = x1
		}
		xa = min(max(xa, 0), len(row)-1)
		xb = min(max(xb, 0), len(row)-1)
		if xa > xb {
			continue
		}
		var lb strings.Builder
		for x := xa; x <= xb; x++ {
			c := row[x]
			if c.W == 0 {
				continue
			}
			r := c.R
			if r == 0 {
				r = ' '
			}
			lb.WriteRune(r)
			lb.WriteString(c.Comb)
		}
		line := strings.TrimRight(lb.String(), " ")
		if y < y1 {
			b.WriteString(line)
			b.WriteByte('\n')
		} else {
			b.WriteString(line)
		}
	}
	return b.String()
}

func (p *terminalPage) copySelection() {
	if p.clip == nil {
		return
	}
	if s := p.selectionText(); s != "" {
		_ = p.clip.WriteClipboard(s)
	}
}

// --- rendering ---

func resolveTermColor(c vt.Color, def gfx.Solid) gfx.Solid {
	if c.IsDefault() {
		return def
	}
	if r, g, b, ok := c.RGB(); ok {
		return gfx.Solid{R: r, G: g, B: b, A: 0xff}
	}
	if idx, ok := c.Index(); ok {
		if idx < 16 {
			return termANSI16[idx]
		}
		if idx < 232 {
			i := int(idx) - 16
			return gfx.Solid{R: termCubeLevels[i/36], G: termCubeLevels[(i/6)%6], B: termCubeLevels[i%6], A: 0xff}
		}
		v := uint8(8 + 10*(int(idx)-232))
		return gfx.Solid{R: v, G: v, B: v, A: 0xff}
	}
	return def
}

func brighten(c vt.Color) vt.Color {
	if idx, ok := c.Index(); ok && idx < 8 {
		return vt.Indexed(idx + 8)
	}
	return c
}

func blendColor(a, b gfx.Solid, t float64) gfx.Solid {
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x)*(1-t) + float64(y)*t))
	}
	return gfx.Solid{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 0xff}
}

func (p *terminalPage) renderLocked() {
	snap := p.emu.Snapshot()
	w, h := max(p.width, 1), max(p.height, 1)
	if p.frame == nil || p.frame.Rect.Dx() != w || p.frame.Rect.Dy() != h {
		p.frame = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	bg0 := termDefaultBG
	pix := p.frame.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = bg0.R, bg0.G, bg0.B, 0xff
	}
	c := gfx.NewCanvas(p.frame)
	selX0, selY0, selX1, selY1, selOK := p.selectionBoundsLocked()
	for ry, row := range snap.Cells {
		if ry >= p.rows {
			break
		}
		y := float64(ry) * p.cellH
		base := y + p.ascent
		for x, cell := range row {
			if cell.W == 0 {
				continue
			}
			wCells := int(cell.W)
			if wCells < 1 {
				wCells = 1
			}
			isCursor := snap.CursorOnScreen && snap.CursorVisible && snap.CursorY == ry && snap.CursorX == x
			selected := selOK && ry >= selY0 && ry <= selY1 &&
				(ry > selY0 || x >= selX0) && (ry < selY1 || x <= selX1)
			fgCol := cell.FG
			if cell.Attr&terminal.AttrBold != 0 {
				fgCol = brighten(fgCol)
			}
			fg := resolveTermColor(fgCol, termDefaultFG)
			bg := resolveTermColor(cell.BG, termDefaultBG)
			if cell.Attr&terminal.AttrReverse != 0 {
				fg, bg = bg, fg
			}
			if isCursor {
				fg, bg = bg, fg
			}
			if selected && !isCursor {
				bg = termSelectionBG
			}
			if cell.Attr&terminal.AttrDim != 0 {
				fg = blendColor(fg, bg, 0.55)
			}
			cellX := float64(x) * p.cellW
			cellW := float64(wCells) * p.cellW
			if bg != termDefaultBG || isCursor {
				c.FillRect(geom.RectXYWH(cellX, y, cellW, p.cellH), gfx.SolidRGBA(bg.R, bg.G, bg.B, bg.A))
			}
			if cell.R != 0 && cell.R != ' ' || cell.Comb != "" {
				face := p.faceNormal
				bold := cell.Attr&terminal.AttrBold != 0
				italic := cell.Attr&terminal.AttrItalic != 0
				switch {
				case bold && italic:
					face = p.faceBoldItalic
				case bold:
					face = p.faceBold
				case italic:
					face = p.faceItalic
				}
				s := string(cell.R) + cell.Comb
				run := text.Shape(face, p.fontSize, s, text.ShapeOptions{})
				text.DrawText(c, run, geom.Pt(cellX, base), gfx.SolidRGBA(fg.R, fg.G, fg.B, fg.A))
			}
			if cell.Attr&terminal.AttrUnderline != 0 {
				u := base + p.fontSize*0.14
				th := math.Max(1, p.fontSize*0.06)
				c.FillRect(geom.RectXYWH(cellX, u, cellW, th), gfx.SolidRGBA(fg.R, fg.G, fg.B, fg.A))
			}
			if cell.Attr&terminal.AttrStrike != 0 {
				sy := base - p.fontSize*0.3
				th := math.Max(1, p.fontSize*0.06)
				c.FillRect(geom.RectXYWH(cellX, sy, cellW, th), gfx.SolidRGBA(fg.R, fg.G, fg.B, fg.A))
			}
		}
	}
	p.dirty = false
}
