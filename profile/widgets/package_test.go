package widgets

import (
	"bytes"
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
}
