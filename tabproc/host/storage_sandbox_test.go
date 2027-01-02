//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/profile"
	"browser/tabproc/proto"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTabSharedStorage(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/listen":
			w.Write([]byte(`<script>let s=false,b=false;function done(){if(s&&b)document.title='received'};onstorage=e=>{if(e.key==='test'&&e.newValue==='persisted'){s=true;done()}};let ch=new BroadcastChannel('test');ch.onmessage=e=>{if(e.data.value===42){b=true;done()}};document.title='ready';</script>`))
		case "/write":
			w.Write([]byte(`<script>localStorage.setItem('large','x'.repeat(200000));localStorage.setItem('test','persisted');let ch=new BroadcastChannel('test');ch.postMessage({value:42});document.title='written';</script>`))
		case "/same":
			w.Write([]byte(`<iframe src='/frame'></iframe><script>onmessage=e=>{if(e.data==='ready')localStorage.setItem('same','yes')};</script>`))
		case "/frame":
			w.Write([]byte(`<script>onstorage=e=>{if(e.key==='same')parent.document.title='same-event'};parent.postMessage('ready','*');</script>`))
		case "/read":
			w.Write([]byte(`<script>document.title=localStorage.getItem('test');</script>`))
		case "/hold":
			w.Write([]byte(`<script>navigator.locks.request('test',()=>{document.title='held';return new Promise(()=>{})});</script>`))
		case "/wait":
			w.Write([]byte(`<script>navigator.locks.request('test',()=>{document.title='acquired'});document.title='waiting';</script>`))
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	prof, err := profile.Open(profile.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if prof != nil {
			prof.Close()
		}
	}()
	start := func(path string) (*Tab, *watcher) {
		t.Helper()
		w := newWatcher()
		tab, err := Start(Options{Profile: prof, Loader: prof.NewLoader(), W: 320, H: 240, Scripting: true, OnFrame: w.onFrame, OnState: w.onState})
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
	a, wa := start("/listen")
	until(wa, "ready")
	b, wb := start("/write")
	until(wb, "written")
	until(wa, "received")
	foreign, _ := b.net.Docs.Top()
	for _, op := range []byte{proto.StorageGet, proto.ChannelOpen, proto.LockRequest} {
		if _, err := a.storageOperation(proto.StorageRequest{Client: uint64(foreign.ID), Op: op, Key: "foreign"}); err == nil {
			t.Fatal("foreign process document accepted", op)
		}
	}
	if v, _ := prof.LocalStorage(srv.URL).Get("test"); v != "persisted" {
		t.Fatal("browser storage", v)
	}
	if v, _ := prof.LocalStorage(srv.URL).Get("large"); len(v) != 200000 {
		t.Fatal("chunked storage write", len(v))
	}
	a.Close()
	b.Close()
	if err := prof.Close(); err != nil {
		t.Fatal(err)
	}
	prof, err = profile.Open(profile.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	c, wc := start("/read")
	until(wc, "persisted")
	old, _ := c.net.Docs.Top()
	if err := c.Navigate(srv.URL + "/same"); err != nil {
		t.Fatal(err)
	}
	until(wc, "same-event")
	for _, op := range []byte{proto.StorageSet, proto.ChannelOpen, proto.LockRequest} {
		if _, err := c.storageOperation(proto.StorageRequest{Client: uint64(old.ID), Op: op, Key: "revoked"}); err == nil {
			t.Fatal("revoked process document accepted", op)
		}
	}
	c.Close()
	holder, wh := start("/hold")
	until(wh, "held")
	other, wo := start("/wait")
	until(wo, "waiting")
	// The browser's shared manager must still have a held and a pending lock.
	key, _ := holder.net.Docs.Top()
	_, coord, ok := holder.storageAuthority(uint64(key.ID))
	if !ok {
		t.Fatal("authority")
	}
	held, pending := coord.Query()
	if len(held) != 1 || len(pending) != 1 {
		t.Fatalf("held=%v pending=%v", held, pending)
	}
	holder.Kill()
	until(wo, "acquired")
	other.Close()
	holder.Close()
}
