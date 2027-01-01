package tab

import (
	"image"

	"browser/tabproc/proto"
)

// favicon is the tab engine's Config.OnFavicon: the decoded, already
// downscaled icon of the top-level document (nil on a new document).
// It crosses to the browser as a bounded PNG notify.
func (t *tab) favicon(img image.Image) {
	b := proto.EncodeFavicon(img)
	if b == nil {
		return // oversized: drop rather than fail the tab
	}
	t.mux.Notify(proto.KFavicon, b)
}
