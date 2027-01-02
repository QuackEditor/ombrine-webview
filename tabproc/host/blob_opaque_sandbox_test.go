//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"fmt"
	"html"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
)

// Each opaque document has its own identity, including under a local top.
// Exercise both read and revoke in both directions, as well as own URLs.
func TestBlobOpaqueDocumentsSandbox(t *testing.T) {
	skipUnavailable(t)
	frame := `<script>
 let own;
 async function denied(u) { try { await fetch(u); return false } catch(e) { return true } }
 addEventListener('message',async e=>{try {
   if(e.data==='check') {
     if(await (await fetch(own)).text()!=='CHILD') throw Error('foreign revoke succeeded');
     URL.revokeObjectURL(own);
     if(!await denied(own)) throw Error('own revoke failed');
     parent.postMessage('done','*');
   } else {
     if(!await denied(e.data)) throw Error('child read parent blob');
     URL.revokeObjectURL(e.data);
     own=URL.createObjectURL(new Blob(['CHILD']));
     if(await (await fetch(own)).text()!=='CHILD') throw Error('child own read failed');
     parent.postMessage(own,'*');
   }
 } catch(e) { parent.postMessage('FAIL:'+e.message,'*') } });
 </script>`
	for _, topKind := range []string{"local", "http", "csp"} {
		frameKinds := []string{"data", "sandbox"}
		if topKind != "local" {
			frameKinds = append(frameKinds, "csp")
		}
		for _, frameKind := range frameKinds {
			t.Run(topKind+"/"+frameKind, func(t *testing.T) {
				var top string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					if r.URL.Path == "/frame" || topKind == "csp" {
						w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
					}
					if r.URL.Path == "/frame" {
						fmt.Fprint(w, frame)
					} else {
						fmt.Fprint(w, top)
					}
				}))
				defer srv.Close()
				var iframe string
				switch frameKind {
				case "data":
					iframe = `<iframe src="` + html.EscapeString("data:text/html,"+url.PathEscape(frame)) + `"></iframe>`
				case "sandbox":
					iframe = `<iframe sandbox="allow-scripts" srcdoc="` + html.EscapeString(frame) + `"></iframe>`
				case "csp":
					iframe = `<iframe src="` + srv.URL + `/frame"></iframe>`
				}
				top = `<script>
    let own=URL.createObjectURL(new Blob(['SECRET']));
    async function denied(u) { try { await fetch(u); return false } catch(e) { return true } }
    addEventListener('message',async e=>{try {
      if(e.data==='done' || e.data.startsWith('FAIL:')) { document.title=e.data; return }
      if(!await denied(e.data)) throw Error('parent read child blob');
      URL.revokeObjectURL(e.data);
      if(await (await fetch(own)).text()!=='SECRET') throw Error('child revoked parent blob');
      e.source.postMessage('check','*');
    } catch(e) {document.title='FAIL:'+e.message} });
    onload=()=>document.querySelector('iframe').contentWindow.postMessage(own,'*');
    </script>` + iframe
				watch := newWatcher()
				tab, err := Start(Options{W: 400, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
				if err != nil {
					t.Fatal(err)
				}
				defer tab.Close()
				target := srv.URL
				if topKind == "local" {
					target = "data:text/html," + url.PathEscape(top)
				}
				if err := tab.Navigate(target); err != nil {
					t.Fatal(err)
				}
				watch.until(t, "opaque blob isolation", func(s proto.State, _ *image.RGBA) bool {
					return s.Title == "done" || strings.HasPrefix(s.Title, "FAIL:")
				})
				watch.mu.Lock()
				title := watch.state.Title
				watch.mu.Unlock()
				if title != "done" {
					t.Fatal(title)
				}
			})
		}
	}
}
