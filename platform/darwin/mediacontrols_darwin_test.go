//go:build darwin && !ios

package darwin

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"browser/platform/osmedia"
)

// TestNowPlayingReal shows a session in Now Playing and reads it back
// from MPNowPlayingInfoCenter; a command handler runs the owner window's
// action. Needs a GUI session.
func TestNowPlayingReal(t *testing.T) {
	if !GUIAvailable() {
		t.Skip("no GUI session")
	}
	win := openTest(t, 200, 150)
	acts := make(chan string, 8)
	win.SetMediaActionHandler(func(a string, _ float64) { acts <- a })
	var art bytes.Buffer
	png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 96, 64)))
	win.SetMediaSession(osmedia.Session{Title: "Ombrine test tone", Artist: "A440 Orchestra", State: "playing",
		Actions: []string{"play", "pause", "nexttrack"}, HasPosition: true, Duration: 60, Position: 5, Rate: 1,
		Artwork: art.Bytes()})
	var artW float64 // the artwork's image width, as MediaPlayer gets it from the handler
	read := func() (title string, state uint64) {
		_ = mainSync(func() {
			withPool(func() {
				c := msg(class("MPNowPlayingInfoCenter"), "defaultCenter")
				state = uint64(msg(c, "playbackState"))
				if info := msg(c, "nowPlayingInfo"); info != 0 {
					title = goString(msg(info, "objectForKey:", nowPlaying.keys["MPMediaItemPropertyTitle"]))
					if a := msg(info, "objectForKey:", nowPlaying.keys["MPMediaItemPropertyArtwork"]); a != 0 {
						if img := msg(a, "imageWithSize:", nsSize{96, 64}); img != 0 {
							artW = sendSize(img, sel("size")).W
						}
					}
				}
			})
		})
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		title, state := read()
		if title == "Ombrine test tone" && state == 1 && artW == 96 {
			break
		}
		if time.Now().After(deadline) {
			nowPlaying.mu.Lock()
			e := nowPlaying.err
			nowPlaying.mu.Unlock()
			t.Fatalf("now playing %q state %d artwork width %v (err %q)", title, state, artW, e)
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = mainSync(func() { nowPlaying.command("nextTrackCommand", 0) })
	select {
	case a := <-acts:
		if a != "nexttrack" {
			t.Errorf("action %q", a)
		}
	case <-time.After(2 * time.Second):
		t.Error("no action")
	}
	win.SetMediaSession(osmedia.Session{State: "none"})
	for deadline = time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if title, state := read(); title == "" && state == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not cleared")
		}
	}
	nowPlaying.mu.Lock()
	defer nowPlaying.mu.Unlock()
	if nowPlaying.err != "" {
		t.Errorf("err %q", nowPlaying.err)
	}
}
