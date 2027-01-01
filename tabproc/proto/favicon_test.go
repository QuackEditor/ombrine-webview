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
	b := EncodeFavicon(img)
	if len(b) == 0 || len(b) > MaxFaviconPNG {
		t.Fatalf("encoded size %d", len(b))
	}
	got, err := DecodeFavicon(b)
	if err != nil || got == nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Bounds().Dx() != 32 || got.Bounds().Dy() != 32 {
		t.Fatalf("bounds %v", got.Bounds())
	}
	// nil clears
	if b := EncodeFavicon(nil); len(b) != 0 {
		t.Fatal("clear should be empty")
	}
	if got, err := DecodeFavicon(nil); err != nil || got != nil {
		t.Fatalf("clear decode: %v %v", got, err)
	}
}

func TestFaviconRejectsBad(t *testing.T) {
	big := image.NewRGBA(image.Rect(0, 0, MaxFaviconSide+1, 8))
	if b := EncodeFavicon(big); b != nil {
		t.Fatal("oversized image should not encode")
	}
	if _, err := DecodeFavicon(make([]byte, MaxFaviconPNG+1)); err == nil {
		t.Fatal("oversized payload should fail")
	}
	if _, err := DecodeFavicon([]byte("not a png")); err == nil {
		t.Fatal("garbage should fail")
	}
	// a PNG header claiming huge dimensions is refused before decoding
	var hdr [33]byte
	copy(hdr[:], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	hdr[16], hdr[17], hdr[18], hdr[19] = 0, 0, 0x10, 0 // width 4096
	hdr[20], hdr[21], hdr[22], hdr[23] = 0, 0, 0x10, 0 // height 4096
	if _, err := DecodeFavicon(hdr[:]); err == nil {
		t.Fatal("huge claimed dimensions should fail")
	}
	_ = color.Black
}
