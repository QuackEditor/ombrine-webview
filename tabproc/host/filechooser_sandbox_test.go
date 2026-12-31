package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
)

// <input type=file>: the browser's chooser after the user's click, the
// chosen file read by the page.
func TestTabFileChooser(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<body style="margin:0"><input type=file id=f accept=".txt" style="display:block;width:200px;height:100px">
<script>
f.onchange = async () => { const x = f.files[0]; document.title = x.name + " " + x.size + " " + (await x.text()); };
document.title = "ready";
</script>`))
	}))
	defer srv.Close()
	asked := make(chan ChooseFilesRequest, 2)
	w := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: w.onFrame, OnState: w.onState,
		OnChooseFiles: func(r ChooseFilesRequest) []ChosenFile {
			asked <- r
			return []ChosenFile{{Name: "notes.txt", Type: "text/plain", Data: []byte("hello"), LastModified: time.Now()}}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	w.until(t, "the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseMove})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: platform.ButtonsLeft})
	tab.SendInput(platform.MouseEvent{X: 50, Y: 50, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	select {
	case r := <-asked:
		if len(r.Accept) != 1 || r.Accept[0] != ".txt" || r.Origin != srv.URL {
			t.Fatalf("request %+v", r)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the browser was not asked")
	}
	w.until(t, "the file in the page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "notes.txt 5 hello" })
}
