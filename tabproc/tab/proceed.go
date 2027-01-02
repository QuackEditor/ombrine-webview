package tab

import (
	"context"
	"net/url"
	"time"

	"browser/tabproc/proto"
)

// proceed is engine.Config.Proceed: the interstitials' "Proceed anyway"
// and "Continue to HTTP site" change the browser's state (a blocker
// exception, a site allowed over http), so the browser decides
// (tabproc/host/interstitial.go). The page loop waits for the answer,
// briefly: the browser never waits on the tab.
func (t *tab) proceed(kind string, u *url.URL) bool {
	if u == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := t.mux.Call(ctx, proto.KProceed, proto.EncodeProceed(proto.Proceed{Kind: kind, URL: u.String()}))
	return err == nil
}
