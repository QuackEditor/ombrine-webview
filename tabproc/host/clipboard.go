package host

// The system clipboard for a tab process (docs/tab-isolation.md,
// "Permissions in tab processes"). The tab asks; the browser decides
// from what it knows itself: the user input it sent to the tab and the
// profile's clipboard-read decision. The tab's own checks (activation,
// permissions) are not trusted.

import (
	"errors"
	"strings"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	// pasteReads bounds the reads one paste shortcut allows (the engine
	// may read for the paste event and again for its default action).
	pasteReads = 4
	// pasteWindow: a busy page may handle the shortcut late, but not
	// after the user went on (any later key press ends it).
	pasteWindow = 10 * time.Second
)

var errClipDenied = errors.New("host: clipboard access refused")

// clipState is the browser's record of a tab's clipboard use.
type clipState struct {
	mu        sync.Mutex
	paste     time.Time // last paste shortcut sent to the tab
	pasteLeft int       // reads that paste still allows
	write     strings.Builder
	writeBad  bool          // the text being received is too long: dropped
	busy      chan struct{} // one system clipboard call at a time
}

// isPaste reports a paste shortcut: Ctrl+V or Cmd+V, Shift+Insert, or a
// Paste key.
func isPaste(e platform.KeyEvent) bool {
	if !e.Down || e.Repeat {
		return false
	}
	m := e.Mods &^ (platform.ModCapsLock | platform.ModNumLock)
	switch {
	case strings.EqualFold(e.Key, "v"):
		return m == platform.ModCtrl || m == platform.ModMeta
	case e.Key == "Insert":
		return m == platform.ModShift
	}
	return e.Key == "Paste"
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

func isModifier(k string) bool {
	switch k {
	case "Control", "Shift", "Alt", "Meta", "AltGraph", "CapsLock", "NumLock", "OS", "Super", "Hyper":
		return true
	}
	return false
}

// mayRead uses up one read of the last paste, or asks the UI whether the
// committed site may read the clipboard (the profile's decision).
func (t *Tab) mayRead() bool {
	t.clip.mu.Lock()
	if t.clip.pasteLeft > 0 && time.Since(t.clip.paste) <= pasteWindow {
		t.clip.pasteLeft--
		t.clip.mu.Unlock()
		return true
	}
	t.clip.mu.Unlock()
	return t.o.ClipboardRead != nil && t.o.ClipboardRead()
}

// clipRead answers a KClipRead.
func (t *Tab) clipRead(r wire.Responder) {
	if t.o.Clipboard == nil || !t.mayRead() {
		r.Error(errClipDenied.Error())
		return
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		r.Error("too many requests at once")
		return
	}
	go func() {
		// The system clipboard may block (another program owns it): on
		// its own goroutine, one call at a time per tab.
		select {
		case t.clip.busy <- struct{}{}:
			defer func() { <-t.clip.busy }()
		default:
			s.Close(errors.New("host: clipboard busy"))
			return
		}
		text, err := t.o.Clipboard.ReadClipboard()
		if err == nil && len(text) > proto.MaxClipText {
			err = errors.New("host: clipboard text too long")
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
// user clicked or pressed a key in the tab within activationWindow.
func (t *Tab) clipWrite(text string, final bool) {
	t.clip.mu.Lock()
	if !t.clip.writeBad {
		if t.clip.write.Len()+len(text) > proto.MaxClipText {
			t.clip.writeBad = true
			t.clip.write.Reset()
		} else {
			t.clip.write.WriteString(text)
		}
	}
	if !final {
		t.clip.mu.Unlock()
		return
	}
	full, bad := t.clip.write.String(), t.clip.writeBad
	t.clip.write.Reset()
	t.clip.writeBad = false
	t.clip.mu.Unlock()
	last := t.lastActivation()
	if bad || t.o.Clipboard == nil || last.IsZero() || time.Since(last) > activationWindow {
		return
	}
	go func() {
		select {
		case t.clip.busy <- struct{}{}:
			defer func() { <-t.clip.busy }()
		case <-t.proc.Done():
			return
		}
		t.o.Clipboard.WriteClipboard(full)
	}()
}
