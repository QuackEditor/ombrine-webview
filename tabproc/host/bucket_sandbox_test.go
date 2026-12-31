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

func TestTabBrowserBuckets(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/write":
			w.Write([]byte(`<script>let r=indexedDB.open('shared',1);r.onupgradeneeded=()=>r.result.createObjectStore('s');r.onerror=()=>document.title='error:'+r.error.name;r.onsuccess=()=>{let db=r.result;db.onversionchange=()=>{document.title='versionchange';db.close()};let tx=db.transaction('s','readwrite');tx.objectStore('s').put({v:42,large:'x'.repeat(200000)},'k');tx.oncomplete=()=>{caches.open('c').then(c=>c.put('/body',new Response('browser body'))).then(()=>document.title='written').catch(e=>document.title=e.name)}};</script>`))
		case "/read":
			w.Write([]byte(`<script>let r=indexedDB.open('shared',2);r.onerror=()=>document.title='error:'+r.error.name;r.onsuccess=()=>{let db=r.result;let q=db.transaction('s').objectStore('s').get('k');q.onsuccess=()=>{caches.match('/body').then(r=>r.text()).then(s=>document.title=q.result.v+':'+q.result.large.length+':'+s).catch(e=>document.title=e.name)}};</script>`))
		}
	}))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	start := func(path string) (*Tab, *watcher) {
		t.Helper()
		w := newWatcher()
		a, e := Start(Options{Profile: p, Loader: p.NewLoader(), W: 320, H: 240, Scripting: true, OnFrame: w.onFrame, OnState: w.onState})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(a.Close)
		if e = a.Navigate(srv.URL + path); e != nil {
			t.Fatal(e)
		}
		return a, w
	}
	until := func(w *watcher, title string) {
		t.Helper()
		w.until(t, title, func(s proto.State, _ *image.RGBA) bool { return s.Title == title })
	}
	a, wa := start("/write")
	until(wa, "written")
	b, wb := start("/read")
	until(wb, "42:200000:browser body")
	until(wa, "versionchange")
	a.Kill()
	a.Close()
	b.Close()
	_, wc := start("/read")
	until(wc, "42:200000:browser body")
}

func TestTabIDBBlockedCrash(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/hold" {
			w.Write([]byte(`<script>let r=indexedDB.open('blocked',1);r.onupgradeneeded=()=>r.result.createObjectStore('s');r.onsuccess=()=>{r.result.onversionchange=()=>document.title='version-kept';document.title='held'};</script>`))
		} else {
			w.Write([]byte(`<script>let r=indexedDB.open('blocked',2);r.onblocked=()=>document.title='blocked';r.onsuccess=()=>document.title='upgraded';</script>`))
		}
	}))
	defer srv.Close()
	p := profile.OpenInMemory()
	defer p.Close()
	start := func(path string) (*Tab, *watcher) {
		t.Helper()
		w := newWatcher()
		a, e := Start(Options{Profile: p, Loader: p.NewLoader(), W: 320, H: 240, Scripting: true, OnFrame: w.onFrame, OnState: w.onState})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(a.Close)
		if e = a.Navigate(srv.URL + path); e != nil {
			t.Fatal(e)
		}
		return a, w
	}
	until := func(w *watcher, title string) {
		t.Helper()
		w.until(t, title, func(s proto.State, _ *image.RGBA) bool { return s.Title == title })
	}
	a, wa := start("/hold")
	until(wa, "held")
	_, wb := start("/upgrade")
	until(wb, "blocked")
	until(wa, "version-kept")
	a.Kill()
	a.Close()
	until(wb, "upgraded")
}
