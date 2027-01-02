//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"

	"browser/profile"
	"browser/tabproc/proto"
)

func TestTabSessionStorageRestart(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/write":
			w.Write([]byte(`<script>sessionStorage.setItem('test','persisted');sessionStorage.setItem('large','x'.repeat(200000));document.title='written';</script>`))
		case "/read":
			w.Write([]byte(`<script>document.title=sessionStorage.getItem('test')+':'+(sessionStorage.getItem('large')||'').length;</script>`))
		case "/frames":
			w.Write([]byte(`<iframe src='/frame'></iframe><script>onmessage=e=>{if(e.data==='ready'){localStorage.setItem('collision','local');sessionStorage.setItem('collision','session')}};</script>`))
		case "/frame":
			w.Write([]byte(`<script>onstorage=e=>{if(e.storageArea===sessionStorage&&e.key==='collision'&&e.newValue==='session')parent.document.title='session-event';};parent.postMessage('ready','*');</script>`))
		}
	}))
	defer srv.Close()
	prof := profile.OpenInMemory()
	defer prof.Close()
	session := new(SessionStorage)
	start := func(path string, state *SessionStorage) (*Tab, *watcher) {
		t.Helper()
		w := newWatcher()
		tab, err := Start(Options{Profile: prof, SessionStorage: state, Loader: prof.NewLoader(), W: 320, H: 240, Scripting: true, OnFrame: w.onFrame, OnState: w.onState})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(tab.Close)
		if err := tab.Navigate(srv.URL + path); err != nil {
			t.Fatal(err)
		}
		return tab, w
	}
	until := func(w *watcher, title string) {
		t.Helper()
		w.until(t, title, func(s proto.State, _ *image.RGBA) bool { return s.Title == title })
	}
	a, wa := start("/write", session)
	until(wa, "written")
	_, isolated := start("/read", new(SessionStorage))
	until(isolated, "null:0")
	a.Kill()
	a.Close()
	b, wb := start("/read", session)
	until(wb, "persisted:200000")
	if err := b.Navigate(srv.URL + "/frames"); err != nil {
		t.Fatal(err)
	}
	until(wb, "session-event")
}
