package proto

import (
	"image"
	"image/color"
	"testing"
)

func TestFaviconRoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	b := EncodeFavicon(7, img)
	if len(b) == 0 || len(b) > MaxFaviconPNG {
		t.Fatalf("encoded size %d", len(b))
	}
	client, got, err := DecodeFavicon(b)
	if err != nil || got == nil || client != 7 {
		t.Fatalf("decode: client %d, %v", client, err)
	}
	if got.Bounds().Dx() != 32 || got.Bounds().Dy() != 32 {
		t.Fatalf("bounds %v", got.Bounds())
	}
	// nil clears: the document ID alone
	if b := EncodeFavicon(9, nil); len(b) != 8 {
		t.Fatal("a clear should be the document ID alone")
	}
	if client, got, err := DecodeFavicon(EncodeFavicon(9, nil)); err != nil || got != nil || client != 9 {
		t.Fatalf("clear decode: client %d, %v %v", client, got, err)
	}
	// a payload without a document ID, or one too long, is refused
	for _, bad := range [][]byte{nil, {1, 2, 3}, make([]byte, 8+MaxFaviconPNG+1)} {
		if _, _, err := DecodeFavicon(bad); err == nil {
			t.Fatalf("payload of %d bytes accepted", len(bad))
		}
	}
}

func TestFaviconRejectsBad(t *testing.T) {
	big := image.NewRGBA(image.Rect(0, 0, MaxFaviconSide+1, 8))
	if b := EncodeFavicon(1, big); b != nil {
		t.Fatal("oversized image should not encode")
	}
	if _, _, err := DecodeFavicon(make([]byte, MaxFaviconPNG+1)); err == nil {
		t.Fatal("oversized payload should fail")
	}
	if _, _, err := DecodeFavicon(append(make([]byte, 8), []byte("not a png")...)); err == nil {
		t.Fatal("garbage should fail")
	}
	// a PNG header claiming huge dimensions is refused before decoding
	var hdr [33]byte
	copy(hdr[:], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	hdr[16], hdr[17], hdr[18], hdr[19] = 0, 0, 0x10, 0 // width 4096
	hdr[20], hdr[21], hdr[22], hdr[23] = 0, 0, 0x10, 0 // height 4096
	if _, _, err := DecodeFavicon(append(make([]byte, 8), hdr[:]...)); err == nil {
		t.Fatal("huge claimed dimensions should fail")
	}
	_ = color.Black
}
