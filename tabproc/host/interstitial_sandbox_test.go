package host

import (
	"context"
	"image"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
		if r.URL.Path == "/link" {
			w.Write([]byte(`<title>plain http</title><a href="http://other.example/">x</a>`))
			return
		}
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
	prompts := make(chan ProceedPrompt, 4)
	answers := make(chan bool, 4)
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
		},
		ConfirmProceed: func(p ProceedPrompt) bool {
			prompts <- p
			return <-answers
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
	if _, ok := tab.net.PeekFailure("httpsonly", mustParse(t, "http://other.example/")); ok {
		t.Fatal("a failure of another URL matched")
	}
	// The user goes past it (Tab to the link, Enter, after the
	// interstitial's input delay): the browser asks; declined, nothing
	// changes.
	pressContinue := func() {
		for _, k := range []string{"Tab", "Enter"} {
			tab.SendInput(platform.KeyEvent{Key: k, Code: k, Down: true})
			tab.SendInput(platform.KeyEvent{Key: k, Code: k})
		}
	}
	// (pressed again until asked: under load the first press may come
	// within the input delay)
	asked := func(press func()) ProceedPrompt {
		t.Helper()
		deadline := time.After(20 * time.Second)
		for {
			press()
			select {
			case p := <-prompts:
				return p
			case <-time.After(700 * time.Millisecond):
			case <-deadline:
				t.Fatal("the browser did not ask")
			}
		}
	}
	time.Sleep(600 * time.Millisecond)
	if p := asked(pressContinue); p.Kind != "httpsonly" || p.URL.String() != target {
		t.Fatalf("prompt %+v", p)
	}
	answers <- false
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	if allowed["insecure.example"] {
		t.Fatal("allowed although declined")
	}
	mu.Unlock()
	// Again, confirmed this time.
	asked(func() {
		tab.SendInput(platform.KeyEvent{Key: "Enter", Code: "Enter", Down: true})
		tab.SendInput(platform.KeyEvent{Key: "Enter", Code: "Enter"})
	})
	answers <- true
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

	// A navigation the page starts that fails: its error page, but the
	// address bar never shows that URL (the page may draw anything).
	if err := tab.Navigate("http://insecure.example/link"); err != nil {
		t.Fatal(err)
	}
	w.until(t, "the page with the link", func(s proto.State, _ *image.RGBA) bool {
		return s.Title == "plain http" && strings.HasSuffix(s.URL, "/link")
	})
	time.Sleep(600 * time.Millisecond)
	for _, k := range []string{"Tab", "Enter"} {
		tab.SendInput(platform.KeyEvent{Key: k, Code: k, Down: true})
		tab.SendInput(platform.KeyEvent{Key: k, Code: k})
	}
	w.until(t, "the interstitial of the page's navigation", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Secure site not available" })
	if u, _, failed := tab.Failed(); failed {
		t.Fatalf("the address bar would show %q, a navigation the page started", u)
	}
}

type errRefused struct{}

func (errRefused) Error() string   { return "connection refused" }
func (errRefused) Timeout() bool   { return false }
func (errRefused) Temporary() bool { return false }
