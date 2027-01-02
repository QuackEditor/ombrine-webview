package tab

import (
	"image"

	"browser/tabproc/proto"
)

// favicon is the tab engine's Config.OnDocFavicon: the decoded, already
// downscaled icon of the top-level document with that document's client
// (nil on a new document). It crosses to the browser as a bounded PNG
// notify that names the document, so the browser can drop an icon of a
// document it has already replaced.
func (t *tab) favicon(client uint64, img image.Image) {
	b := proto.EncodeFavicon(client, img)
	if b == nil {
		return // oversized: drop rather than fail the tab
	}
	t.mux.Notify(proto.KFavicon, b)
}
