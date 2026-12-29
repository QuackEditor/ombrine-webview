package host

// The system clipboard for a tab process (docs/tab-isolation.md,
// "Permissions in tab processes"). The tab asks; the browser decides
// from what it knows itself: the user input it sent to the tab and the
// profile's clipboard-read decision. The tab's own checks (activation,
// permissions) are not trusted.

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	// pasteReads: one read per paste shortcut (the engine reads once for
	// the paste event and its default action).
	pasteReads = 1
	// pasteWindow: a busy page may handle the shortcut late, but not
	// after the user went on (any later key press, a new top-level
	// document or hiding the tab ends it).
	pasteWindow = 10 * time.Second
	// clipWait bounds waiting for the system clipboard before a read.
	clipWait = 3 * time.Second
)

var errClipDenied = errors.New("host: clipboard access refused")

// clipState is the browser's record of a tab's clipboard use.
type clipState struct {
	mu        sync.Mutex
	paste     time.Time // last paste shortcut sent to the tab
	pasteLeft int       // reads that paste still allows
	copyCmd   time.Time // last Copy or Cut chosen in the browser's menu
	gen       uint64    // counts top-level documents and hidings: a read admitted before answers nothing after
	write     strings.Builder
	writeBad  bool          // the text being received is too long: dropped
	pending   *string       // the latest accepted copy, not yet written (older ones are replaced)
	writing   bool          // a goroutine writes pending
	busy      chan struct{} // one system clipboard call at a time
	reading   chan struct{} // one read waiting or running
}

// isPaste reports a paste shortcut as the engine takes them
// (engine/editkeys.go): Cmd+V on macOS, Ctrl+V and Shift+Insert
// elsewhere, with Shift for paste as plain text; or a Paste key.
func isPaste(e platform.KeyEvent) bool {
	return isPasteOn(runtime.GOOS, e)
}

func isPasteOn(goos string, e platform.KeyEvent) bool {
	if !e.Down || e.Repeat {
		return false
	}
	accel := platform.ModCtrl
	if goos == "darwin" {
		accel = platform.ModMeta
	}
	m := e.Mods &^ (platform.ModCapsLock | platform.ModNumLock)
	switch {
	case strings.EqualFold(e.Key, "v"):
		return m&^platform.ModShift == accel
	case e.Key == "Insert":
		return goos != "darwin" && m == platform.ModShift
	}
	return e.Key == "Paste" && m&^platform.ModShift == 0
}

// clipReset ends the last paste's reads and outdates reads in progress:
// the top-level document changed, or the tab was hidden.
func (t *Tab) clipReset() {
	t.clip.mu.Lock()
	t.clip.pasteLeft = 0
	t.clip.gen++
	t.clip.mu.Unlock()
}

// noteClipInput records paste shortcuts; any other key press ends the
// previous paste's reads.
func (t *Tab) noteClipInput(ev platform.Event) {
	e, ok := ev.(platform.KeyEvent)
	if !ok || !e.Down || e.Repeat {
		return
	}
	t.clip.mu.Lock()
	defer t.clip.mu.Unlock()
	if isPaste(e) {
		t.clip.paste, t.clip.pasteLeft = time.Now(), pasteReads
		return
	}
	if !isModifier(e.Key) {
		t.clip.pasteLeft = 0
	}
}

// noteCopyCommand: the user chose Copy or Cut in the browser's menu or
// toolbar; the copy that follows may be written as after a click.
func (t *Tab) noteCopyCommand() {
	t.clip.mu.Lock()
	t.clip.copyCmd = time.Now()
	t.clip.mu.Unlock()
}

// notePasteCommand: the user chose Paste in the browser's context menu
// or touch selection toolbar; it allows a read as a paste shortcut does.
func (t *Tab) notePasteCommand() {
	t.clip.mu.Lock()
	t.clip.paste, t.clip.pasteLeft = time.Now(), pasteReads
	t.clip.mu.Unlock()
}

func isModifier(k string) bool {
	switch k {
	case "Control", "Shift", "Alt", "Meta", "AltGraph", "CapsLock", "NumLock", "OS", "Super", "Hyper":
		return true
	}
	return false
}

// mayRead uses up one read of the last paste, or asks the UI whether the
// committed site may read the clipboard (the profile's decision); gen is
// the document generation the read is for.
func (t *Tab) mayRead() (ok bool, gen uint64) {
	t.clip.mu.Lock()
	gen = t.clip.gen
	if t.clip.pasteLeft > 0 && time.Since(t.clip.paste) <= pasteWindow {
		t.clip.pasteLeft--
		t.clip.mu.Unlock()
		return true, gen
	}
	t.clip.mu.Unlock()
	return t.o.ClipboardRead != nil && t.o.ClipboardRead(), gen
}

func (t *Tab) clipGen() uint64 {
	t.clip.mu.Lock()
	defer t.clip.mu.Unlock()
	return t.clip.gen
}

// clipRead answers a KClipRead.
func (t *Tab) clipRead(r wire.Responder) {
	select {
	case t.clip.reading <- struct{}{}:
	default:
		r.Error("host: clipboard busy") // another read of the tab waits
		return
	}
	ok, gen := t.mayRead()
	if t.o.Clipboard == nil || !ok {
		<-t.clip.reading
		r.Error(errClipDenied.Error())
		return
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		<-t.clip.reading
		r.Error("too many requests at once")
		return
	}
	go func() {
		defer func() { <-t.clip.reading }()
		// The system clipboard may block (another program owns it): on
		// its own goroutine, one call at a time per tab; a copy being
		// written is waited for, a while.
		wait := time.NewTimer(clipWait)
		defer wait.Stop()
		select {
		case t.clip.busy <- struct{}{}:
			defer func() { <-t.clip.busy }()
		case <-wait.C:
			s.Close(errors.New("host: clipboard busy"))
			return
		case <-r.Canceled():
			s.Close(nil)
			return
		case <-t.proc.Done():
			return
		}
		text, err := t.o.Clipboard.ReadClipboard()
		if err == nil && len(text) > proto.MaxClipText {
			err = errors.New("host: clipboard text too long")
		}
		if err == nil && t.clipGen() != gen {
			err = errClipDenied // for a document that is gone, or a hidden tab
		}
		if err != nil {
			s.Close(err)
			return
		}
		_, err = s.Write([]byte(text))
		s.Close(err)
	}()
}

// clipWrite takes a KClipWrite part; a complete text is copied if the
// user clicked or pressed a key in the tab within activationWindow. Only
// the latest text waits for the system clipboard: an older one not yet
// written is replaced, so a tab holds at most one.
func (t *Tab) clipWrite(text string, final bool) {
	if t.o.Clipboard == nil {
		return
	}
	t.clip.mu.Lock()
	defer t.clip.mu.Unlock()
	if !t.clip.writeBad {
		if t.clip.write.Len()+len(text) > proto.MaxClipText {
			t.clip.writeBad = true
			t.clip.write.Reset()
		} else {
			t.clip.write.WriteString(text)
		}
	}
	if !final {
		return
	}
	full, bad := t.clip.write.String(), t.clip.writeBad
	t.clip.write.Reset()
	t.clip.writeBad = false
	last := t.lastActivation()
	if c := t.clip.copyCmd; c.After(last) {
		last = c // a Copy or Cut chosen in the browser's menu
	}
	if bad || last.IsZero() || time.Since(last) > activationWindow {
		return
	}
	t.clip.pending = &full
	if !t.clip.writing {
		t.clip.writing = true
		go t.clipWriter()
	}
}

// clipWriter writes the pending copies, one at a time, in order.
func (t *Tab) clipWriter() {
	for {
		t.clip.mu.Lock()
		text := t.clip.pending
		t.clip.pending = nil
		if text == nil {
			t.clip.writing = false
			t.clip.mu.Unlock()
			return
		}
		t.clip.mu.Unlock()
		select {
		case t.clip.busy <- struct{}{}:
		case <-t.proc.Done():
			t.clip.mu.Lock()
			t.clip.writing, t.clip.pending = false, nil
			t.clip.mu.Unlock()
			return
		}
		t.o.Clipboard.WriteClipboard(*text)
		<-t.clip.busy
	}
}
