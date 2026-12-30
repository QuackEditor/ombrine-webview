package tab

// The media session's artwork (KMediaArtwork): the engine fetched and
// decoded it here, in the sandbox; the browser gets a PNG of at most
// proto.MaxArtworkSide and proto.MaxArtworkPNG (the browser decodes it
// again with those limits, host/mediasession.go, and encodes its own).

import (
	"image"

	"browser/platform/osmedia"
	"browser/tabproc/proto"
)

// The tab's PNG is what the OS controls take.
const (
	_ = uint(proto.MaxArtworkPNG - osmedia.MaxArtworkPNG)
	_ = uint(osmedia.MaxArtworkPNG - proto.MaxArtworkPNG)
	_ = uint(proto.MaxArtworkSide - osmedia.MaxArtworkSide)
	_ = uint(osmedia.MaxArtworkSide - proto.MaxArtworkSide)
)

// artworkPNG encodes img for KMediaArtwork (nil: none, or no size fits).
func artworkPNG(img image.Image) []byte { return osmedia.ArtworkPNG(img) }
