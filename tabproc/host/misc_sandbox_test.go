//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/netload"
	"browser/platform"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMiscSandbox(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html lang=fr><p id=p>Bonjour le monde</p><input type=password value=secret><pre>do not translate</pre><script>window.addEventListener('wheel',e=>e.preventDefault(),{passive:false});onload=()=>{let s=getSelection();let r=document.createRange();r.selectNodeContents(document.getElementById('p'));s.removeAllRanges();s.addRange(r);document.title='ready'}</script>`)
	}))
	defer srv.Close()
	watch := newWatcher()
	menus := make(chan uint64, 1)
	tab, e := Start(Options{OnContextMenu: func(m proto.ContextMenu, _ Opener) {
		select {
		case menus <- m.ID:
		default:
		}
	}, W: 500, H: 400, Loader: netload.NewLoader(), Scripting: true, OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "ready", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	if v := tab.MiscCall(proto.Misc{Op: "selection", N: 7}); v.Text != "Bonjour" {
		t.Fatalf("selection %q", v.Text)
	}
	if v := tab.MiscCall(proto.Misc{Op: "wheel", Wheel: platform.WheelEvent{X: 20, Y: 20, DY: 100, Mods: platform.ModCtrl}}); !v.Flag {
		t.Fatal("wheel not canceled")
	}
	info := tab.MiscCall(proto.Misc{Op: "info"}).Info
	if !info.Allowed || info.Doc == 0 || info.Lang != "fr" {
		t.Fatalf("info %+v", info)
	}
	batch := tab.MiscCall(proto.Misc{Op: "next", Generation: info.Doc, N: 40, Chars: 6000}).Batch
	tr := map[int]string{}
	for _, b := range batch.Blocks {
		if strings.Contains(b.Text, "secret") || strings.Contains(b.Text, "do not translate") {
			t.Fatal("excluded text exported")
		}
		tr[b.ID] = "Hello world"
	}
	if len(tr) == 0 {
		t.Fatal("empty translation")
	}
	got := tab.MiscCall(proto.Misc{Op: "apply", Generation: info.Doc, Translations: tr}).Batch
	if got.Err != "" || got.Done == 0 {
		t.Fatalf("apply %+v", got)
	}
	tab.MiscCall(proto.Misc{Op: "show", Generation: info.Doc, Flag: true})
	if v := tab.MiscCall(proto.Misc{Op: "selection", N: 100}); v.Text != "Bonjour le monde" {
		t.Fatalf("restore %q", v.Text)
	}
	if v := tab.MiscCall(proto.Misc{Op: "selection", Doc: info.Doc + 100, N: 100}); v.Text != "" {
		t.Fatal("stale selection")
	}
	tab.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseDown, Button: platform.ButtonRight, Buttons: platform.ButtonsRight})
	tab.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseUp, Button: platform.ButtonRight})
	select {
	case id := <-menus:
		if ref := tab.MiscCall(proto.Misc{Op: "inspect", ID: id}).Text; !strings.HasPrefix(ref, "e") {
			t.Fatalf("missing inspect reference %q", ref)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no context menu")
	}

}
func TestBlobAcrossSandboxTabs(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, image.NewRGBA(image.Rect(0, 0, 1, 1)))
			return
		}
		u := r.URL.Query().Get("blob")
		if u == "" {
			fmt.Fprint(w, `<script>onload=()=>{let b=new Blob(['<title>blob document</title>'],{type:'text/html'}),h=URL.createObjectURL(b),h2=URL.createObjectURL(b);fetch('/image').then(r=>r.blob()).then(b=>document.title=h+'|'+URL.createObjectURL(b)+'|'+h2)}</script>`)
		} else {
			if r.URL.Query().Get("revoke") != "" {
				fmt.Fprintf(w, `<script>URL.revokeObjectURL(%q)</script>`, u)
			}
			fmt.Fprintf(w, `<script>fetch(%q).then(r=>r.text()).then(s=>document.title=s).catch(e=>document.title='denied')</script>`, u)
		}
	}))
	defer srv.Close()
	start := func() (*Tab, *watcher) {
		watch := newWatcher()
		tab, e := Start(Options{W: 300, H: 200, Loader: netload.NewLoader(), Scripting: true, OnFrame: watch.onFrame, OnState: watch.onState})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(tab.Close)
		return tab, watch
	}
	a, wa := start()
	a.Navigate(srv.URL)
	var blob, imageBlob, aliasBlob string
	wa.until(t, "blob created", func(s proto.State, _ *image.RGBA) bool {
		if strings.HasPrefix(s.Title, "blob:") {
			parts := strings.Split(s.Title, "|")
			if len(parts) != 3 {
				return false
			}
			blob, imageBlob, aliasBlob = parts[0], parts[1], parts[2]
			return true
		}
		return false
	})
	a.blobs.mu.Lock()
	first, alias := a.blobs.entries[blob], a.blobs.entries[aliasBlob]
	shared := first != nil && alias != nil && &first.data[0] == &alias.data[0]
	a.blobs.mu.Unlock()
	if !shared {
		t.Fatal("URLs of one Blob duplicate backing bytes")
	}
	b, wb := start()
	b.Navigate(srv.URL + "?blob=" + url.QueryEscape(blob))
	wb.until(t, "cross tab fetch", func(s proto.State, _ *image.RGBA) bool { return s.Title == "<title>blob document</title>" })
	c, wc := start()
	d, _ := a.net.Docs.Top()
	if e := c.NavigateFrom(imageBlob, a.withContext(d), ""); e != nil {
		t.Fatal(e)
	}
	wc.until(t, "blob document", func(s proto.State, _ *image.RGBA) bool { return !s.Loading && c.URL() == imageBlob })
	b.Navigate(srv.URL + "?revoke=1&blob=" + url.QueryEscape(blob))
	wb.until(t, "cross tab revocation", func(s proto.State, _ *image.RGBA) bool { return s.Title == "denied" })
	b.Navigate(srv.URL + "?blob=" + url.QueryEscape(aliasBlob))
	wb.until(t, "surviving alias", func(s proto.State, _ *image.RGBA) bool { return s.Title == "<title>blob document</title>" })
	oldBlob := blob
	a.Navigate(srv.URL)
	wa.until(t, "new creator document", func(s proto.State, _ *image.RGBA) bool {
		if strings.HasPrefix(s.Title, "blob:") && !strings.HasPrefix(s.Title, oldBlob+"|") {
			parts := strings.Split(s.Title, "|")
			if len(parts) != 3 {
				return false
			}
			blob = parts[0]
			return true
		}
		return false
	})
	b.Navigate(srv.URL + "?blob=" + url.QueryEscape(blob))
	wb.until(t, "new blob fetched", func(s proto.State, _ *image.RGBA) bool { return s.Title == "<title>blob document</title>" })
	a.Close()
	b.Navigate(srv.URL + "?blob=" + url.QueryEscape(blob))
	wb.until(t, "creator closed", func(s proto.State, _ *image.RGBA) bool { return s.Title == "denied" })
}

func TestBlobInheritedDocumentLifetime(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<button style="position:absolute;left:0;top:0;width:180px;height:80px" onclick="document.getElementById('f').remove();document.title='removed'">close</button><script>onmessage=e=>document.title=e.data;onload=()=>{let f=document.createElement('iframe');f.id='f';f.style.marginTop='120px';f.srcdoc="<script>parent.postMessage(URL.createObjectURL(new Blob(['child'],{type:'text/plain'})),'*')\u003c/script>";document.body.appendChild(f)}</script>`)
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, e := Start(Options{W: 400, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	var u string
	watch.until(t, "inherited creator", func(s proto.State, _ *image.RGBA) bool {
		if strings.HasPrefix(s.Title, "blob:") {
			u = s.Title
			return true
		}
		return false
	})
	top, _ := tab.net.Docs.Top()
	tab.blobs.mu.Lock()
	entry := tab.blobs.entries[u]
	var owner uint64
	if entry != nil {
		owner = entry.doc
	}
	tab.blobs.mu.Unlock()
	if owner == 0 || owner == uint64(top.ID) {
		t.Fatal("inherited document has no separate lifetime")
	}
	tab.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseMove})
	tab.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 20, Y: 20, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	watch.until(t, "creator removed", func(s proto.State, _ *image.RGBA) bool { return s.Title == "removed" })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := tab.net.Docs.Get(broker.DocID(owner)); !ok {
			if _, ok := tab.net.Docs.Get(top.ID); !ok {
				t.Fatal("parent authority removed")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("removed inherited document retained blob lifetime")
}

func TestBlobLocalDocument(t *testing.T) {
	skipUnavailable(t)
	watch := newWatcher()
	tab, e := Start(Options{W: 400, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	src := `<p id=p>local selection</p><script>onload=()=>{let r=document.createRange(),s=getSelection();r.selectNodeContents(document.getElementById('p'));s.removeAllRanges();s.addRange(r);fetch(URL.createObjectURL(new Blob(['local']))).then(r=>r.text()).then(s=>document.title=s)}</script>`
	if e := tab.Navigate("data:text/html," + url.PathEscape(src)); e != nil {
		t.Fatal(e)
	}
	watch.until(t, "opaque local blob", func(s proto.State, _ *image.RGBA) bool { return s.Title == "local" })
	if s := tab.MiscCall(proto.Misc{Op: "selection", N: 100}).Text; s != "local selection" {
		t.Fatalf("local selection %q", s)
	}
}
