package osmedia

import (
	"bytes"
	"image"
	"image/png"

	"golang.org/x/image/draw"
)

// The artwork the OS media controls get (Session.Artwork): a PNG the
// browser encodes, at most MaxArtworkSide a side and MaxArtworkPNG
// long, so every backend takes it whole.
const (
	MaxArtworkSide = 512
	MaxArtworkPNG  = 120 << 10
)

// ArtworkPNG encodes img as Session.Artwork: scaled down to
// MaxArtworkSide, then halved until the PNG fits MaxArtworkPNG (nil for
// no image, or when even 64 px does not fit).
func ArtworkPNG(img image.Image) []byte {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	for side := MaxArtworkSide; side >= 64; side /= 2 {
		var src image.Image = img
		if max(w, h) > side {
			scale := float64(side) / float64(max(w, h))
			dw, dh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
			dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
			src = dst
		}
		var out bytes.Buffer
		if png.Encode(&out, src) == nil && out.Len() <= MaxArtworkPNG {
			return out.Bytes()
		}
	}
	return nil
}
