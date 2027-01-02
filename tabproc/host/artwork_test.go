package host

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
	"time"

	"browser/netload"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A tab's artwork is decoded only as a PNG within the limits; anything
// else is no artwork, never a panic.
func TestDecodeArtwork(t *testing.T) {
	ok := pngOf(t, proto.MaxArtworkSide, 10)
	if img := decodeArtwork(ok); img == nil || img.Bounds().Dx() != proto.MaxArtworkSide {
		t.Fatalf("a %d px PNG: %v", proto.MaxArtworkSide, img)
	}
	// A header that claims a huge image over a tiny body.
	huge := pngOf(t, 1, 1)
	huge[16], huge[17], huge[18], huge[19] = 0x7f, 0, 0, 0 // IHDR width: about 2^31
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	for name, b := range map[string][]byte{
		"empty": nil, "garbage": []byte("not a png"), "too wide": pngOf(t, proto.MaxArtworkSide+1, 1),
		"too tall": pngOf(t, 1, proto.MaxArtworkSide+1), "truncated": ok[:len(ok)/2], "huge header": huge,
	} {
		if img := decodeArtwork(b); img != nil {
			t.Errorf("%s: decoded %v", name, img.Bounds())
		}
	}
}

// An oversized artwork or one sent as a call fails the tab.
func TestMediaArtworkMsg(t *testing.T) {
	tb := new(Tab)
	if err := tb.mediaArtworkMsg(wire.Msg{Payload: make([]byte, proto.MaxArtworkPNG+1)}); err == nil {
		t.Error("oversized artwork accepted")
	}
	if err := tb.mediaArtworkMsg(wire.Msg{ID: 1, Payload: pngOf(t, 4, 4)}); err == nil {
		t.Error("artwork as a call accepted")
	}
	if err := tb.mediaArtworkMsg(wire.Msg{Payload: pngOf(t, 4, 4)}); err != nil || tb.media.art == nil {
		t.Fatalf("artwork: %v", err)
	}
	tb.mediaCommitted()
	if tb.media.art != nil {
		t.Error("artwork kept after a commit")
	}
	tb.mediaArtworkMsg(wire.Msg{Payload: pngOf(t, 4, 4)})
	if err := tb.mediaArtworkMsg(wire.Msg{}); err != nil || tb.media.art != nil {
		t.Errorf("empty artwork did not clear: %v", err)
	}
}

// A report held back by the report gap is the old document's: a
// top-level commit drops it, so the new site never names it.
func TestMediaCommitDropsPending(t *testing.T) {
	got := make(chan MediaSession, 4)
	tb := &Tab{net: broker.NewNet(nil, netload.NewLoader())}
	tb.o.OnMediaSession = func(s MediaSession) { got <- s }
	tb.media.last = time.Now() // within the gap: held back
	old := proto.MediaSession{Title: "Old site", State: "playing"}
	if err := tb.mediaSessionMsg(wire.Msg{Payload: old.Encode()}); err != nil {
		t.Fatal(err)
	}
	tb.mediaCommitted()
	select {
	case s := <-got:
		t.Errorf("the old document's report delivered after a commit: %+v", s)
	case <-time.After(3 * mediaReportGap):
	}
	next := proto.MediaSession{Title: "New site", State: "playing"}
	if err := tb.mediaSessionMsg(wire.Msg{Payload: next.Encode()}); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-got:
		if s.Title != "New site" {
			t.Errorf("%+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Error("the new document's report not delivered")
	}
}
