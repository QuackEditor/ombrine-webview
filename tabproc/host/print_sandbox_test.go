//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"bytes"
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/engine"
	"browser/netload"
	"browser/tabproc/proto"
)

func TestTabPrintAndSave(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><title>Print me</title><p>Hello print</p>`))
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, err := Start(Options{W: 400, H: 300, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	tab.Navigate(srv.URL)
	watch.until(t, "page", func(s proto.State, _ *image.RGBA) bool { return s.Title == "Print me" && !s.Loading })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab.BeginPrint()
	// Scrolling beyond the first 30 thumbnails requests 60 pages.
	pages, _, err := tab.PrintPreview(ctx, engine.PrintSettings{}, 0.25, 60)
	if err != nil || len(pages) == 0 {
		t.Fatalf("extended preview: %v pages=%d", err, len(pages))
	}
	pdf, info, err := tab.PrintToPDF(ctx, engine.PrintSettings{})
	tab.EndPrint()
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || info.Pages < 1 {
		t.Fatalf("pdf: %v pages=%d len=%d", err, info.Pages, len(pdf))
	}
	saved, err := tab.SavePage(ctx, engine.SaveOptions{Format: engine.SaveHTMLOnly})
	if err != nil || saved == nil || !bytes.Contains(saved.Data, []byte("Hello print")) {
		t.Fatalf("save: %v %+v", err, saved)
	}
}
