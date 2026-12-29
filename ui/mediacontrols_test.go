package ui

import (
	"math"
	"sync"
	"testing"
	"time"

	"browser/engine"
	"browser/platform/headless"
	"browser/platform/osmedia"
)

// mediaWin is a headless window with OS media controls.
type mediaWin struct {
	*headless.Window
	mu   sync.Mutex
	last osmedia.Session
	fn   func(string, float64)
}

func (w *mediaWin) SetMediaSession(s osmedia.Session) {
	w.mu.Lock()
	w.last = s
	w.mu.Unlock()
}

func (w *mediaWin) SetMediaActionHandler(fn func(string, float64)) {
	w.mu.Lock()
	w.fn = fn
	w.mu.Unlock()
}

func (w *mediaWin) shown() osmedia.Session {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// The controls show the tab that started playing last (a playing one
// first), a private tab without its title, and follow tabs closing;
// "focus" switches to the shown tab.
func TestMediaControlsChoice(t *testing.T) {
	h := &kbdHarness{t: t, win: headless.New(900, 600), done: make(chan error, 1)}
	mw := &mediaWin{Window: h.win}
	got := make(chan *Browser, 1)
	go func() {
		h.done <- run(Config{Window: mw, Home: "about:blank", Width: 900, Height: 530, Quiet: true}, func(b *Browser) { got <- b })
	}()
	select {
	case h.b = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("browser did not start")
	}
	t.Cleanup(h.close)
	var a, b *tab
	h.onUI(func(br *Browser) {
		a = br.cur()
		br.openNewTab()
		b = br.cur()
	})
	report := func(tb *tab, s engine.MediaSession) {
		h.onUI(func(br *Browser) { br.mediaSessionChanged(tb, tb.x.pageGen.Load(), s) })
	}
	report(a, engine.MediaSession{Title: "A", State: "playing", Origin: "https://a.example", Actions: []string{"play", "pause"}})
	if s := mw.shown(); s.Title != "A" || s.Artist != "a.example" || s.State != "playing" {
		t.Fatalf("%+v", s)
	}
	report(b, engine.MediaSession{Title: "B", State: "playing"})
	if s := mw.shown(); s.Title != "B" {
		t.Errorf("latest: %+v", s)
	}
	report(b, engine.MediaSession{Title: "B", State: "paused"})
	if s := mw.shown(); s.Title != "A" {
		t.Errorf("a playing one first: %+v", s)
	}
	mw.mu.Lock()
	fn := mw.fn
	mw.mu.Unlock()
	if fn == nil {
		t.Fatal("no action handler")
	}
	fn("focus", math.NaN())
	h.onUI(func(br *Browser) {
		if br.cur() != a {
			t.Error("focus did not switch to the playing tab")
		}
		a.priv = true
		br.publishMedia()
	})
	if s := mw.shown(); s.Title != "Private tab" || s.Artist != "" {
		t.Errorf("private: %+v", s)
	}
	h.onUI(func(br *Browser) {
		a.priv = false
		for i, x := range br.tabs {
			if x == a {
				br.closeTab(i)
				break
			}
		}
	})
	if s := mw.shown(); s.Title != "B" || s.State != "paused" {
		t.Errorf("after close: %+v", s)
	}
	// A page's artist line cannot hide the site.
	report(b, engine.MediaSession{Title: "Verify", Artist: "bank.example", State: "playing", Origin: "https://attacker.example"})
	if s := mw.shown(); s.Artist != "bank.example · attacker.example" {
		t.Errorf("site: %+v", s)
	}
	report(b, engine.MediaSession{Title: "Song", Artist: "attacker.example", State: "playing", Origin: "https://attacker.example"})
	if s := mw.shown(); s.Artist != "attacker.example" {
		t.Errorf("site as artist: %+v", s)
	}
	// A discarded tab's session goes.
	report(b, engine.MediaSession{Title: "B", State: "paused", Origin: "https://b.example"})
	h.onUI(func(br *Browser) {
		br.openNewTab() // b in the background
		br.discard(b, discardState{})
	})
	if s := mw.shown(); s.State != "none" {
		t.Errorf("after discard: %+v", s)
	}
}
