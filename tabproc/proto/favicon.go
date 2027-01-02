package proto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
)

// The engine decodes and downscales a favicon to at most 64x64 before its
// OnFavicon callback; the tab sends it to the browser as PNG. The payload
// is bounded on both sides, and the browser re-checks the decoded image.
//
// The payload names the top-level document the icon belongs to: an
// eight-byte little-endian client ID, then the PNG. The browser accepts
// an icon only for the document it committed itself, so one still in
// flight from a document that has been replaced is dropped there instead
// of being stored for the new document's origin.
const (
	MaxFaviconPNG  = 128 << 10
	MaxFaviconSide = 64
)

var errFavicon = errors.New("invalid favicon")

// EncodeFavicon is the tab's side: nil clears the icon (no PNG after
// the document ID). nil is returned for an image that cannot be sent.
func EncodeFavicon(client uint64, img image.Image) []byte {
	if img == nil {
		out := make([]byte, 8)
		binary.LittleEndian.PutUint64(out, client)
		return out
	}
	b := img.Bounds()
	if b.Dx() > MaxFaviconSide || b.Dy() > MaxFaviconSide {
		return nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil || buf.Len() > MaxFaviconPNG {
		return nil
	}
	out := make([]byte, 8, 8+buf.Len())
	binary.LittleEndian.PutUint64(out, client)
	return append(out, buf.Bytes()...)
}

// DecodeFavicon is the browser's side: the payload is untrusted. It returns
// the client the tab says the icon belongs to and the icon; img is nil
// when the icon is cleared. client is the tab's claim: the caller binds
// it to its own record of the tab's documents.
func DecodeFavicon(b []byte) (client uint64, img image.Image, err error) {
	if len(b) < 8 || len(b) > 8+MaxFaviconPNG {
		return 0, nil, errFavicon
	}
	client = binary.LittleEndian.Uint64(b)
	b = b[8:]
	if len(b) == 0 {
		return client, nil, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, nil, errFavicon
	}
	if cfg.Width > MaxFaviconSide || cfg.Height > MaxFaviconSide || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, nil, errFavicon
	}
	img, err = png.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, nil, errFavicon
	}
	if img.Bounds().Dx() > MaxFaviconSide || img.Bounds().Dy() > MaxFaviconSide {
		return 0, nil, errFavicon
	}
	return client, img, nil
}
