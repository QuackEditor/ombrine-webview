package proto

import (
	"bytes"
	"errors"
	"image"
	"image/png"
)

// The engine decodes and downscales a favicon to at most 64x64 before its
// OnFavicon callback; the tab sends it to the browser as PNG. The payload
// is bounded on both sides, and the browser re-checks the decoded image.
const (
	MaxFaviconPNG  = 128 << 10
	MaxFaviconSide = 64
)

var errFavicon = errors.New("invalid favicon")

// EncodeFavicon is the tab's side: nil clears the icon (empty payload).
func EncodeFavicon(img image.Image) []byte {
	if img == nil {
		return []byte{}
	}
	b := img.Bounds()
	if b.Dx() > MaxFaviconSide || b.Dy() > MaxFaviconSide {
		return nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil || buf.Len() > MaxFaviconPNG {
		return nil
	}
	return buf.Bytes()
}

// DecodeFavicon is the browser's side: the payload is untrusted. An empty
// payload clears the icon.
func DecodeFavicon(b []byte) (image.Image, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if len(b) > MaxFaviconPNG {
		return nil, errFavicon
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, errFavicon
	}
	if cfg.Width > MaxFaviconSide || cfg.Height > MaxFaviconSide || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errFavicon
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errFavicon
	}
	if img.Bounds().Dx() > MaxFaviconSide || img.Bounds().Dy() > MaxFaviconSide {
		return nil, errFavicon
	}
	return img, nil
}
