package host

import (
	"errors"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// faviconMessage handles the tab's KFavicon notify: a PNG-bounded decoded
// favicon for the top-level document it names (no image: clear). The icon
// reaches the browser only for the document the broker committed last,
// under that document's URL from the broker's record: an icon still in
// flight when its document was replaced is dropped, not stored for the
// next document's origin.
func (t *Tab) faviconMessage(m wire.Msg) {
	if m.ID != 0 {
		t.fail(errors.New("host: bad favicon message"))
		return
	}
	client, img, err := proto.DecodeFavicon(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad favicon"))
		return
	}
	if t.o.OnFavicon == nil {
		return
	}
	// The tab's claim of the document is checked against the broker's
	// record: an icon (or a clear) for any other document is dropped.
	top, ok := t.net.Docs.Top()
	if !ok || uint64(top.ID) != client || top.URL == nil {
		return
	}
	if img == nil {
		t.o.OnFavicon("", nil)
		return
	}
	t.o.OnFavicon(top.URL.String(), img)
}
