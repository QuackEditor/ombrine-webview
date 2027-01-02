//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/download"
	"browser/netload"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTabResponseDownloads(t *testing.T) {
	skipUnavailable(t)
	for _, kind := range []string{"blob", "smallblob", "data", "post"} {
		t.Run(kind, func(t *testing.T) {
			payload := strings.Repeat("z", 100000)
			if kind == "smallblob" {
				payload = "small blob"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/file" {
					b, _ := io.ReadAll(r.Body)
					if len(b) < 70000 {
						t.Errorf("POST body: %d", len(b))
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Disposition", `attachment; filename="../../export.bin"`)
					io.WriteString(w, payload)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				js := `var a=document.createElement('a');a.download='../../export.bin';document.body.appendChild(a);`
				switch kind {
				case "blob", "smallblob":
					js += `a.href=URL.createObjectURL(new Blob(['` + payload + `'],{type:'application/octet-stream'}));a.click();URL.revokeObjectURL(a.href);`
				case "data":
					js += `a.href='data:application/octet-stream,` + payload + `';a.click();`
				case "post":
					js = `var f=document.createElement('form');f.method='POST';f.action='/file';var i=document.createElement('input');i.name='body';i.value='` + strings.Repeat("a", 80000) + `';f.appendChild(i);document.body.appendChild(f);f.submit();`
				}
				io.WriteString(w, `<body><script>setTimeout(function(){try{`+js+`;document.title="done"}catch(e){document.title=String(e)}},200)</script>`)
			}))
			defer srv.Close()
			dir := t.TempDir()
			save := make(chan download.SaveRequest, 1)
			got := make(chan string, 1)
			dm := download.NewManager(download.Config{Loader: netload.NewLoader(), Dir: func() string { return dir }, AskWhereToSave: func() bool { return true }, AskSave: func(s download.SaveRequest) { save <- s; s.Reply(filepath.Join(dir, s.Name), true) }})
			defer dm.Close()
			tab, err := Start(Options{W: 100, H: 100, Scripting: true, Loader: netload.NewLoader(), OnDownload: func(d Download) {
				if d.Response == nil {
					t.Error("response lost")
					return
				}
				got <- d.Origin
				u, _ := url.Parse(d.URL)
				dm.StartResponse(download.Request{URL: u, Initiator: d.Initiator, InitiatorOrigin: d.Origin, Suggested: d.Suggested, UserInitiated: true}, d.Response, d.Stream, d.Abort)
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer tab.Close()
			tab.Navigate(srv.URL)
			select {
			case origin := <-got:
				if origin != srv.URL {
					t.Fatal("forged origin", origin)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("no transferred download")
			}
			select {
			case s := <-save:
				if strings.ContainsAny(s.Name, "/\\") || s.Name == "" {
					t.Fatal("unsafe name", s.Name)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("no sanitized save request")
			}
			lifecycleWait(t, "download bytes", func() bool { items := dm.List(); return len(items) == 1 && items[0].State == download.StateComplete })
			items := dm.List()
			b, err := os.ReadFile(items[0].Path)
			if err != nil || string(b) != payload {
				t.Fatalf("body length %d, error %v", len(b), err)
			}
		})
	}
}
