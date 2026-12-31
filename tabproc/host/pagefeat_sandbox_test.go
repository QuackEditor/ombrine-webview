//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"browser/netload"
	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFeatureDesktopAndScreen(t *testing.T) {
	skipUnavailable(t)
	uas := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uas <- r.UserAgent()
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<meta name=viewport content="width=device-width"><script>document.title=screen.width+':'+innerWidth;screen.addEventListener('change',()=>document.title=screen.width+':'+innerWidth)</script>`)
	}))
	defer srv.Close()
	loader := netload.NewLoader()
	loader.UserAgent = netload.AndroidUA()
	watch := newWatcher()
	tab, e := Start(Options{W: 360, H: 500, MobileViewport: true, Scripting: true, Loader: loader, OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.SetScreen(proto.Screen{OK: true, Info: platform.ScreenInfo{Monitor: image.Rect(0, 0, 800, 600)}})
	tab.Navigate(srv.URL)
	watch.until(t, "mobile viewport", func(s proto.State, _ *image.RGBA) bool { return s.Title == "800:360" })
	initialUA := <-uas
	if initialUA != netload.AndroidUA() {
		t.Fatalf("mobile UA %q", initialUA)
	}
	tab.Command(proto.Command{Op: proto.CmdDesktopSite, N: 1})
	tab.Command(proto.Command{Op: proto.CmdReload})
	select {
	case ua := <-uas:
		if ua != netload.DesktopSiteUA() || ua == initialUA {
			t.Fatalf("desktop UA %q", ua)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no reload")
	}
	watch.until(t, "desktop viewport", func(s proto.State, _ *image.RGBA) bool { return s.Title == "800:980" })
	tab.SetScreen(proto.Screen{OK: true, Info: platform.ScreenInfo{Monitor: image.Rect(0, 0, 1000, 600)}})
	watch.until(t, "screen change", func(s proto.State, _ *image.RGBA) bool { return s.Title == "1000:980" })
}
func TestFeatureReader(t *testing.T) {
	skipUnavailable(t)
	article := `<title>Article</title><article><h1>A long article</h1>` + strings.Repeat(`<p>The council met on Tuesday to discuss a proposal for a new park. Its members agreed that further study was needed before a vote. This report describes the discussion and the plans in detail.</p>`, 12) + `</article>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, article)
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, e := Start(Options{W: 500, H: 400, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "available reader", func(s proto.State, _ *image.RGBA) bool { return s.ReaderAvailable })
	tab.Command(proto.Command{Op: proto.CmdReader})
	watch.until(t, "active reader", func(s proto.State, _ *image.RGBA) bool { return s.ReaderActive })
	tab.Command(proto.Command{Op: proto.CmdReader})
	watch.until(t, "exit reader", func(s proto.State, _ *image.RGBA) bool { return !s.ReaderActive && s.ReaderAvailable })
}
func featurePDF() []byte {
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R >>", "<< /Length 4096 >>\nstream\n" + strings.Repeat(" ", 4096) + "\nendstream"}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := []int{0}
	for i, o := range objs {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 5\n0000000000 65535 f \n")
	for _, o := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", x)
	return b.Bytes()
}
func TestFeaturePDF(t *testing.T) {
	skipUnavailable(t)
	pdf := featurePDF()
	saved := make(chan Download, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-pdf")
		w.Write(pdf)
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, e := Start(Options{W: 600, H: 500, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState, OnDownload: func(d Download) { saved <- d }})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL + "/document.pdf")
	watch.until(t, "PDF viewer", func(s proto.State, _ *image.RGBA) bool { return s.PDF && s.PDFZoom > 0 })
	watch.mu.Lock()
	z := watch.state.PDFZoom
	watch.mu.Unlock()
	tab.Command(proto.Command{Op: proto.CmdPDFZoom, N: 1})
	watch.until(t, "zoom in", func(s proto.State, _ *image.RGBA) bool { return s.PDFZoom > z })
	tab.Command(proto.Command{Op: proto.CmdPDFZoom, N: -1})
	watch.until(t, "zoom out", func(s proto.State, _ *image.RGBA) bool { return s.PDFZoom <= z })
	tab.Command(proto.Command{Op: proto.CmdPDFZoom, N: 0})
	if !tab.SavePDFViewer() {
		t.Fatal("save refused")
	}
	select {
	case d := <-saved:
		defer d.Abort()
		if d.URL != srv.URL+"/document.pdf" || !bytes.Equal(d.Response.Body, pdf) {
			t.Fatal("wrong PDF bytes or URL")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no save")
	}
	// The hostile child's response stream is refused, even for this document.
	tab.download(wire.Msg{Payload: proto.EncodeDownload(proto.Download{URL: srv.URL + "/document.pdf", Transfer: 999})})
	select {
	case d := <-saved:
		d.Abort()
		t.Fatal("tab-made bytes accepted")
	case <-time.After(50 * time.Millisecond):
	}
}
func TestFeatureDrop(t *testing.T) {
	skipUnavailable(t)
	path := filepath.Join(t.TempDir(), "dropped.txt")
	if e := os.WriteFile(path, []byte("only dropped bytes"), 0600); e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<body style="margin:0"><input type=file id=f style="width:250px;height:80px"><textarea id=t style="display:block;width:250px;height:80px"></textarea><script>f.onchange=()=>{let r=new FileReader();r.onload=()=>document.title=f.files[0].name+':'+r.result;r.readAsText(f.files[0])};t.oninput=()=>document.title=t.value;document.title='ready'</script>`)
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, e := Start(Options{W: 400, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "drop page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	r := &fakeResponder{}
	tab.dropCall(wire.Msg{ID: 1, Payload: proto.EncodeFeature(uint64(1))}, r)
	if r.err == "" {
		t.Fatal("files before drop")
	}
	tab.ExternalDrag(platform.DragEvent{Kind: platform.DragEnter, X: 30, Y: 30, HasFiles: true})
	tab.ExternalDrag(platform.DragEvent{Kind: platform.DragDrop, X: 30, Y: 30, HasFiles: true, Files: []string{path}})
	watch.until(t, "dropped bytes", func(s proto.State, _ *image.RGBA) bool { return s.Title == "dropped.txt:only dropped bytes" })
	tab.features.mu.Lock()
	id := tab.features.dropID
	tab.features.mu.Unlock()
	r = &fakeResponder{}
	tab.dropCall(wire.Msg{ID: 1, Payload: proto.EncodeFeature(id)}, r)
	if r.err == "" {
		t.Fatal("drop replay")
	}
	tab.ExternalDrag(platform.DragEvent{Kind: platform.DragEnter, X: 30, Y: 120})
	tab.ExternalDrag(platform.DragEvent{Kind: platform.DragDrop, X: 30, Y: 120, Text: "dropped text"})
	watch.until(t, "dropped text", func(s proto.State, _ *image.RGBA) bool { return s.Title == "dropped text" })
}
func TestFeatureSpellingMarked(t *testing.T) {
	skipUnavailable(t)
	checker := &featureSpell{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<body style="margin:0"><textarea id=t style="font:20px monospace;width:260px;height:80px"></textarea><script>t.focus();document.title='ready'</script>`)
	}))
	defer srv.Close()
	watch := newWatcher()
	menus := make(chan proto.ContextMenu, 4)
	tab, e := Start(Options{W: 400, H: 200, Scripting: true, Loader: netload.NewLoader(), Spell: checker, OnFrame: watch.onFrame, OnState: watch.onState, OnContextMenu: func(m proto.ContextMenu, _ Opener) { menus <- m }})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "spelling field", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	tab.SendInput(platform.KeyEvent{Down: true, Key: "teh cat ", Text: "teh cat "})
	watch.until(t, "spelling underline", func(s proto.State, img *image.RGBA) bool {
		if img == nil {
			return false
		}
		for y := 15; y < 35; y++ {
			for x := 2; x < 45; x++ {
				c := img.RGBAAt(x, y)
				if c.R > 180 && c.G < 80 && c.B < 80 {
					return true
				}
			}
		}
		return false
	})
	tab.SendInput(platform.MouseEvent{X: 8, Y: 10, Kind: platform.MouseDown, Button: platform.ButtonRight, Buttons: 2})
	tab.SendInput(platform.MouseEvent{X: 8, Y: 10, Kind: platform.MouseUp, Button: platform.ButtonRight})
	select {
	case m := <-menus:
		if m.Misspelled != "teh" || len(m.Suggestions) == 0 || m.Suggestions[0] != "the" {
			t.Fatalf("menu %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing spelling menu")
	}
}
func TestFeatureTouchAndLayout(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>layout</title><div style="height:6000px">scrollable</div>`)
	}))
	defer srv.Close()
	watch := newWatcher()
	pending := make(chan bool, 8)
	tab, e := Start(Options{W: 400, H: 300, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: func(s proto.State) {
		watch.onState(s)
		if s.LayoutPending {
			select {
			case pending <- true:
			default:
			}
		}
	}})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "fast touch commit", func(s proto.State, _ *image.RGBA) bool { return s.TouchPan && !s.Loading })
	tab.SetVisible(false)
	tab.Trim(true)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, e := tab.mux.Call(ctx, proto.KConfirmClose, nil); e != nil {
		t.Fatal(e)
	}
	tab.SetVisible(true)
	select {
	case <-pending:
	case <-time.After(5 * time.Second):
		t.Fatal("no pending layout state")
	}
	watch.until(t, "layout restored", func(s proto.State, _ *image.RGBA) bool { return !s.LayoutPending })
}

func TestFeatureLocalPDF(t *testing.T) {
	skipUnavailable(t)
	saved := make(chan Download, 1)
	watch := newWatcher()
	tab, e := Start(Options{W: 500, H: 400, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState, OnDownload: func(d Download) { saved <- d }})
	if e != nil {
		t.Fatal(e)
	}
	defer tab.Close()
	pdf := featurePDF()
	tab.Navigate("data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf))
	watch.until(t, "local PDF", func(s proto.State, _ *image.RGBA) bool { return s.PDF })
	if !tab.SavePDFViewer() {
		t.Fatal("local save refused")
	}
	select {
	case d := <-saved:
		defer d.Abort()
		data := append([]byte(nil), d.Response.Body...)
		if d.Stream != nil {
			for {
				b, e := d.Stream.Next()
				data = append(data, b...)
				if e != nil {
					if e != io.EOF {
						t.Fatal(e)
					}
					break
				}
			}
		}
		if !bytes.Equal(data, pdf) || !d.UserInitiated || !strings.HasPrefix(d.URL, "data:") {
			t.Fatal("wrong local save")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no local PDF transfer")
	}
}
