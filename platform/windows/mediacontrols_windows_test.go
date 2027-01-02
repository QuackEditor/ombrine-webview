//go:build windows

package windows

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"browser/platform/osmedia"
)

// TestSMTCReal shows a session in the window's
// SystemMediaTransportControls, with artwork: every WinRT call must
// succeed (a wrong vtable slot or IID fails here). A Next media key sent with SendInput
// reaches the handler where the shell routes it to the session (logged,
// not required: it depends on the desktop session).
func TestSMTCReal(t *testing.T) {
	win := openTest(t, 300, 200)
	waitExpose(t, win)
	acts := make(chan string, 8)
	win.SetMediaActionHandler(func(a string, _ float64) { acts <- a })
	art := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range art.Pix {
		art.Pix[i] = byte(i)
	}
	var artPNG bytes.Buffer
	png.Encode(&artPNG, art)
	win.SetMediaSession(osmedia.Session{Title: "Ombrine test tone", Artist: "A440 Orchestra", State: "playing",
		Actions: []string{"play", "pause", "nexttrack", "previoustrack"}, Artwork: artPNG.Bytes()})
	time.Sleep(1500 * time.Millisecond)
	errOf := func() string {
		win.media.mu.Lock()
		defer win.media.mu.Unlock()
		return win.media.err
	}
	if e := errOf(); e != "" {
		t.Fatalf("SMTC: %s", e)
	}
	sendKeys([]kbInput{
		{Type: inputKeyboard, Ki: keybdInput{Vk: 0xB0}}, // VK_MEDIA_NEXT_TRACK
		{Type: inputKeyboard, Ki: keybdInput{Vk: 0xB0, Flags: keyeventfKeyUp}},
	})
	select {
	case a := <-acts:
		t.Logf("media key: %s", a)
		if a != "nexttrack" {
			t.Errorf("media key gave %q", a)
		}
	case <-time.After(3 * time.Second):
		t.Log("media key did not reach the session (desktop session without media key routing?)")
	}
	win.SetMediaSession(osmedia.Session{State: "paused", Actions: []string{"play"}})
	win.SetMediaSession(osmedia.Session{State: "none"})
	time.Sleep(500 * time.Millisecond)
	if e := errOf(); e != "" {
		t.Fatalf("SMTC: %s", e)
	}
}
