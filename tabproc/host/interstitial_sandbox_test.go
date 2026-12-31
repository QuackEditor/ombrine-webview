package host

import (
	"context"
	"image"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// HTTPS-Only in a tab process: the browser upgrades the tab's top-level
// navigation (its profile decides), the tab shows the same interstitial
// as in one process (the error crosses typed), the address bar would
// show the failed URL without a padlock (Failed), and "Continue to HTTP
// site" works only through the browser, which records the choice.
func TestTabHTTPSOnly(t *testing.T) {
	skipUnavailable(t)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>plain http</title>`))
	}))
	defer plain.Close()
	tr := netload.NewTransport()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if _, port, _ := net.SplitHostPort(addr); port == "443" {
			return nil, &net.OpError{Op: "dial", Net: network, Err: errRefused{}}
		}
		var d net.Dialer
		return d.DialContext(ctx, network, plain.Listener.Addr().String())
	}
	l := netload.NewLoader()
	l.Client = &http.Client{Transport: tr}
	var mu sync.Mutex
	allowed := map[string]bool{}
	w := newWatcher()
	tab, err := Start(Options{W: 400, H: 300, Loader: l, OnFrame: w.onFrame, OnState: w.onState,
		UpgradeHTTP: func(u *url.URL) bool {
			mu.Lock()
			defer mu.Unlock()
			return !allowed[u.Hostname()]
		},
		AllowInsecureHTTP: func(u *url.URL) {
			mu.Lock()
			allowed[u.Hostname()] = true
			mu.Unlock()
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	target := "http://insecure.example/"
	if err := tab.Navigate(target); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the HTTPS-Only interstitial", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Secure site not available" })
	if u, tls, ok := tab.Failed(); !ok || u != target || tls {
		t.Fatalf("failure record %q %v %v", u, tls, ok)
	}
	// No input: the browser refuses (the tab asks directly).
	if _, _, took := tab.net.TakeFailure("httpsonly", mustParse(t, "http://other.example/")); took {
		t.Fatal("a failure of another URL was taken")
	}
	// The user goes past it: Tab to the link, Enter, after the
	// interstitial's input delay.
	time.Sleep(600 * time.Millisecond)
	for _, k := range []string{"Tab", "Enter"} {
		tab.SendInput(platform.KeyEvent{Key: k, Code: k, Down: true})
		tab.SendInput(platform.KeyEvent{Key: k, Code: k})
	}
	w.until(t, "the http page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "plain http" })
	mu.Lock()
	ok := allowed["insecure.example"]
	mu.Unlock()
	if !ok {
		t.Fatal("the browser did not record the choice")
	}
	if _, _, failed := tab.Failed(); failed {
		t.Fatal("a failure is still recorded after the page loaded")
	}
}

type errRefused struct{}

func (errRefused) Error() string   { return "connection refused" }
func (errRefused) Timeout() bool   { return false }
func (errRefused) Temporary() bool { return false }
