package host

import (
	"errors"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// faviconMessage handles the tab's KFavicon notify: a PNG-bounded decoded
// favicon for the current top-level document (empty payload clears it).
func (t *Tab) faviconMessage(m wire.Msg) {
	if m.ID != 0 {
		t.fail(errors.New("host: bad favicon message"))
		return
	}
	img, err := proto.DecodeFavicon(m.Payload)
	if err != nil {
		t.fail(errors.New("host: bad favicon"))
		return
	}
	if t.o.OnFavicon != nil {
		t.o.OnFavicon(img)
	}
}
