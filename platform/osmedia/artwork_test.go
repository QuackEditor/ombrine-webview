package osmedia

import (
	"bytes"
	"image"
	"image/png"
	"math/rand/v2"
	"testing"
)

// ArtworkPNG fits any image in MaxArtworkSide and MaxArtworkPNG,
// halving noise until it fits, and keeps the aspect.
func TestArtworkPNG(t *testing.T) {
	if ArtworkPNG(nil) != nil || ArtworkPNG(image.NewRGBA(image.Rect(0, 0, 0, 5))) != nil {
		t.Error("artwork for no image")
	}
	noise := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range noise.Pix {
		noise.Pix[i] = byte(r.Uint32())
	}
	for name, c := range map[string]struct {
		img  image.Image
		w, h int
	}{
		"small": {image.NewGray(image.Rect(0, 0, 40, 30)), 40, 30},
		"wide":  {image.NewGray(image.Rect(10, 10, 1034, 522)), 512, 256},
		"noise": {noise, 0, 0},
	} {
		b := ArtworkPNG(c.img)
		if b == nil || len(b) > MaxArtworkPNG {
			t.Errorf("%s: %d bytes", name, len(b))
			continue
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width > MaxArtworkSide || cfg.Height > MaxArtworkSide {
			t.Errorf("%s: %v %dx%d", name, err, cfg.Width, cfg.Height)
		}
		if c.w != 0 && (cfg.Width != c.w || cfg.Height != c.h) {
			t.Errorf("%s: %dx%d, want %dx%d", name, cfg.Width, cfg.Height, c.w, c.h)
		}
		if c.w == 0 && cfg.Width != 2*cfg.Height {
			t.Errorf("%s: %dx%d lost the aspect", name, cfg.Width, cfg.Height)
		}
	}
}
