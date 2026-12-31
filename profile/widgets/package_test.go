package widgets

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
)

func TestPackageRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create("Puzzle", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("<html>game</html>")
	nested := bytes.Repeat([]byte{1}, 100000)
	_, err = s.Apply(w.ID, Change{Write: map[string][]byte{"index.html": original, "img/hero.png": nested}, PreviewTests: []PreviewTest{{Expect: "private-check"}}, Thumbnail: []byte("local-thumbnail")})
	if err != nil {
		t.Fatal(err)
	}
	icon := bytes.Repeat([]byte{121}, IconBytes)
	if err = s.SetIcon(w.ID, icon); err != nil {
		t.Fatal(err)
	}
	var dst bytes.Buffer
	if err = s.WritePackage(w.ID, &dst); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(dst.Bytes(), []byte("local-thumbnail")) || bytes.Contains(dst.Bytes(), []byte("private-check")) {
		t.Fatal("local metadata exported")
	}
	pkg, err := ReadPackage(dst.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := s.InstallPackage(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, ok := s.Get(imported.ID)
	if !ok || got.ID == w.ID || got.Source != Imported || got.Kind != Offline || !bytes.Equal(got.Icon, icon) || got.Name != w.Name {
		t.Fatal("installation metadata")
	}
	if data, err := s.ReadFile(got.ID, "img/hero.png"); err != nil || !bytes.Equal(data, nested) {
		t.Fatal("missing nested asset", err)
	}
	if len(s.Thumbnail(got.ID)) != 0 || string(s.Thumbnail(w.ID)) != "local-thumbnail" {
		t.Fatal("thumbnail not local")
	}
	if _, err = s.Apply(w.ID, Change{Write: map[string][]byte{"index.html": []byte("update")}, Thumbnail: []byte("new")}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Undo(w.ID); err != nil || string(s.Thumbnail(w.ID)) != "local-thumbnail" {
		t.Fatal("undo thumbnail", err)
	}
	if _, err = s.InstallPackage(&Package{header: pkg.header, files: map[string][]byte{"index.html": original, "./bad": nil}}); err == nil || len(s.List()) != 2 {
		t.Fatal("partial installation")
	}
	if _, err := s.CopyImported(got.ID, imported.Invalidated(), "Stale"); err == nil {
		t.Fatal("accepted stale snapshot")
	}
	if _, err := s.OfflineSource(got.ID); err == nil {
		t.Fatal("exported imported source")
	}
	copyApp, err := s.CopyImported(got.ID, got.Invalidated(), "Copy")
	if err != nil {
		t.Fatal(err)
	}
	if copyApp.ID == got.ID || copyApp.Source != Made || !bytes.Equal(copyApp.Icon, icon) {
		t.Fatal("invalid copy")
	}
	if data, err := s.ReadFile(copyApp.ID, "img/hero.png"); err != nil || !bytes.Equal(data, nested) {
		t.Fatal("lost copied asset", err)
	}
}

func TestSignedUpdates(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	original, err := s.Create("Puzzle", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(original.ID, Change{Write: map[string][]byte{"index.html": []byte("one"), "obsolete.js": []byte("old")}}); err != nil {
		t.Fatal(err)
	}
	export := func(w Widget) *Package {
		t.Helper()
		var b bytes.Buffer
		if err := s.WritePackage(w.ID, &b); err != nil {
			t.Fatal(err)
		}
		p, err := ReadPackage(b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := export(original)
	installed, err := s.InstallPackage(first)
	if err != nil {
		t.Fatal(err)
	}
	id := installed.ID
	if err = s.Rename(id, "My puzzle"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetFavorite(id, true); err != nil {
		t.Fatal(err)
	}
	if err = s.SetTile(id, "small"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p := export(original); p.Release() != 1 || !bytes.Equal(p.header.Signature, first.header.Signature) {
		t.Fatal("unstable export")
	}
	if _, err = s.Apply(original.ID, Change{Write: map[string][]byte{"index.html": []byte("two")}, Delete: []string{"obsolete.js"}}); err != nil {
		t.Fatal(err)
	}
	second := export(original)
	if second.Release() != 2 || len(s.PackageUpdates(second)) != 1 {
		t.Fatal("missing update")
	}
	duplicate, err := s.Duplicate(original.ID, original.Name)
	if err != nil {
		t.Fatal(err)
	}
	export(duplicate)
	if _, err = s.Apply(duplicate.ID, Change{Write: map[string][]byte{"index.html": []byte("other")}}); err != nil {
		t.Fatal(err)
	}
	other := export(duplicate)
	if len(s.PackageUpdates(other)) != 0 || s.UpdatePackage(id, 1, other) == nil || s.UpdatePackage(id, 2, second) == nil || s.UpdatePackage(original.ID, 2, second) == nil {
		t.Fatal("wrong key, target or revision")
	}
	if err = s.UpdatePackage(id, 1, second); err != nil {
		t.Fatal(err)
	}
	if s.UpdatePackage(id, 2, first) == nil || s.UpdatePackage(id, 2, second) == nil {
		t.Fatal("accepted older or identical release")
	}
	if _, err = s.ReadFile(id, "obsolete.js"); err == nil {
		t.Fatal("removed asset survived")
	}
	if got, _ := s.Get(id); got.Name != "My puzzle" || !got.Favorite || got.Tile != "small" {
		t.Fatal(got)
	}
	if _, err = s.Restore(id, 2, 1); err != nil {
		t.Fatal(err)
	}
	if r, ok := s.InstalledRelease(id); !ok || r.Release != 1 || r.Revision != 3 {
		t.Fatal(r)
	}
	if _, err = s.ReadFile(id, "obsolete.js"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Undo(original.ID); err != nil {
		t.Fatal(err)
	}
	if p := export(original); p.Release() != 3 || len(s.PackageUpdates(p)) != 1 {
		t.Fatal("publication counter rolled back")
	}
}

func TestPackageFormats(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w, err := s.Create("Puzzle", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(w.ID, Change{Write: map[string][]byte{"index.html": []byte("first")}}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = s.WritePackage(w.ID, &b); err != nil {
		t.Fatal(err)
	}
	signed, err := ReadPackage(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	repack := func(h packageHeader, body string) (*Package, error) {
		t.Helper()
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		data, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"ombrine.json": data, "files/index.html": []byte(body)} {
			f, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		return ReadPackage(buf.Bytes())
	}
	if _, err = repack(signed.header, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err = repack(signed.header, "changed"); err == nil {
		t.Fatal("changed code accepted")
	}
	modified := signed.header
	modified.Release++
	if _, err = repack(modified, "first"); err == nil {
		t.Fatal("changed release accepted")
	}
	modified = signed.header
	modified.Version = 1
	if _, err = repack(modified, "first"); err == nil {
		t.Fatal("mixed formats accepted")
	}
	legacy, err := repack(packageHeader{Version: 1, Kind: Offline, Name: "Puzzle"}, "first")
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.InstallPackage(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.PackageUpdates(signed)) != 0 || s.UpdatePackage(old.ID, 1, signed) == nil {
		t.Fatal("unsigned install offered update")
	}
}

func TestOpenBundled(t *testing.T) {
	source := OpenMemory()
	defer source.Close()
	app, err := source.Create("Example", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	packageFor := func(body string) *Package {
		t.Helper()
		if _, err := source.Apply(app.ID, Change{Write: map[string][]byte{"index.html": []byte(body)}}); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := source.WritePackage(app.ID, &buf); err != nil {
			t.Fatal(err)
		}
		pkg, err := ReadPackage(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	s := OpenMemory()
	defer s.Close()
	first := packageFor("one")
	icon := bytes.Repeat([]byte{255}, IconBytes)
	id, err := s.OpenBundled(first, icon)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Rename(id, "My copy"); err != nil {
		t.Fatal(err)
	}
	next := packageFor("two")
	got, err := s.OpenBundled(next, nil)
	if err != nil || got != id || len(s.List()) != 1 {
		t.Fatal("created another copy", got, err)
	}
	w, _ := s.Get(got)
	data, err := s.ReadFile(got, "index.html")
	if err != nil || string(data) != "one" || w.Name != "My copy" || !bytes.Equal(w.Icon, icon) {
		t.Fatal("existing copy changed", err)
	}
	another, err := s.InstallPackage(first)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.MarkOpened(another.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OpenBundled(first, nil); err != nil || got != another.ID {
		t.Fatal("wrong copy", got, err)
	}
}
