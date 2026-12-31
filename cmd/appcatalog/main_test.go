package main

import (
	"browser/netload"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"browser/internal/appcatalog"
	"browser/profile/widgets"
)

func TestCatalogRoundTrip(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "private")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(run(key, true, "", "", "", 0))
	if run(key, true, "", "", "", 0) == nil {
		t.Fatal("overwrote signing keys")
	}
	s := widgets.OpenMemory()
	defer s.Close()
	w, err := s.Create("Puzzle", widgets.Offline, nil, widgets.Made)
	check(err)
	_, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("example")}})
	check(err)
	f, err := os.Create(filepath.Join(dir, "puzzle.ombrine"))
	check(err)
	check(s.WritePackage(w.ID, f))
	check(f.Close())
	check(os.WriteFile(filepath.Join(dir, "listings.json"), []byte(`[{"slug":"puzzle","category":"games","publisher":"Studio","description":"An offline puzzle."}]`), 0600))
	ctx := context.Background()
	open := func(folder string) *appcatalog.Source {
		t.Helper()
		path := filepath.Join(dir, folder, "trust.json")
		src, err := appcatalog.Open(path, dir)
		check(err)
		return src
	}
	build := func(folder string, n uint64) {
		t.Helper()
		check(run(key, false, dir, filepath.Join(dir, folder), ".", n))
	}
	build("new", 2)
	bundle, err := appcatalog.OpenBundle(filepath.Join(dir, "new", "trust.json"), "")
	check(err)
	if !bundle.Bundled() || bundle.Current() == nil || len(bundle.Current().Apps) != 1 {
		t.Fatal("bundled catalogue was not ready at launch")
	}
	source := open("new")
	if source.Bundled() || source.Current() != nil {
		t.Fatal("unrequested refresh")
	}
	check(source.Refresh(ctx, nil))
	a := source.Current().Apps[0]
	if a.Category != "games" {
		t.Fatal(a)
	}
	pkg, err := source.Package(ctx, nil, a.Digest)
	check(err)
	if pkg.Name() != w.Name || pkg.Release() != 1 {
		t.Fatal(a)
	}
	// Serve the same static files through an isolated TLS transport.
	server := httptest.NewTLSServer(http.FileServer(http.Dir(filepath.Join(dir, "new"))))
	defer server.Close()
	raw, err := os.ReadFile(filepath.Join(dir, "new", "trust.json"))
	check(err)
	var trust appcatalog.Trust
	check(json.Unmarshal(raw, &trust))
	trust.Base = server.URL
	raw, err = json.Marshal(trust)
	check(err)
	check(os.WriteFile(filepath.Join(dir, "https.json"), raw, 0600))
	if _, err := appcatalog.OpenBundle(filepath.Join(dir, "https.json"), ""); err == nil {
		t.Fatal("remote catalogue accepted as bundled")
	}
	remote, err := appcatalog.Open(filepath.Join(dir, "https.json"), "")
	check(err)
	loader := netload.NewLoader()
	loader.Client = server.Client()
	check(remote.Refresh(ctx, loader))
	_, err = remote.Package(ctx, loader, a.Digest)
	check(err)
	check(os.WriteFile(filepath.Join(dir, "new", a.Digest+".ombrine"), []byte("changed"), 0600))
	if _, err = source.Package(ctx, nil, a.Digest); err == nil {
		t.Fatal("changed package accepted")
	}
	build("old", 1)
	old := open("old")
	if old.Current().Sequence != 2 || old.Refresh(ctx, nil) == nil {
		t.Fatal("cached sequence rolled back")
	}
	check(os.WriteFile(filepath.Join(dir, "new", "catalog.json.sig"), []byte("{}"), 0600))
	if source.Refresh(ctx, nil) == nil || source.Current().Sequence != 2 {
		t.Fatal("lost known good cache")
	}
}
