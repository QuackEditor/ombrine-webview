package tab

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"browser/tabproc/proto"
)

// A tab's artwork fits the browser's limits for KMediaArtwork.
func TestArtworkPNG(t *testing.T) {
	b := artworkPNG(image.NewGray(image.Rect(0, 0, 2048, 1024)))
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || len(b) > proto.MaxArtworkPNG || cfg.Width != proto.MaxArtworkSide || cfg.Height != proto.MaxArtworkSide/2 {
		t.Errorf("%d bytes, %v %dx%d", len(b), err, cfg.Width, cfg.Height)
	}
}
