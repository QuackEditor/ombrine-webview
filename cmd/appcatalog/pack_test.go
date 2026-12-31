package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"browser/internal/appcatalog"
	"browser/profile/widgets"
)

func writeApp(t *testing.T, dir, slug, release, html string) {
	t.Helper()
	d := filepath.Join(dir, slug)
	if err := os.MkdirAll(filepath.Join(d, "files", "js"), 0755); err != nil {
		t.Fatal(err)
	}
	meta := `{"name":"Tide","release":` + release + `,"category":"games","publisher":"Ombrine","description":"A test app."}`
	for name, data := range map[string]string{"app.json": meta, "files/index.html": html, "files/js/app.js": "1"} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for i := range 32 {
		img.Set(i, i, color.NRGBA{200, 40, 40, 255})
	}
	f, err := os.Create(filepath.Join(d, "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// pack builds signed packages a catalogue accepts, with one key per app
// derived from the seed, and refuses release numbers that go back or are
// reused for other content.
func TestPack(t *testing.T) {
	dir := t.TempDir()
	apps := filepath.Join(dir, "apps")
	seed := filepath.Join(dir, "seed")
	if err := newSeed(seed); err != nil {
		t.Fatal(err)
	}
	if newSeed(seed) == nil {
		t.Fatal("overwrote the seed")
	}
	writeApp(t, apps, "tide", "1", "<p>one")
	writeApp(t, apps, "tide-two", "1", "<p>one")
	if err := pack(apps, seed, filepath.Join(dir, "r1"), ""); err != nil {
		t.Fatal(err)
	}
	read := func(name string) *widgets.Package {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		p, err := widgets.ReadPackage(b)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := read("r1/tide.ombrine"), read("r1/tide-two.ombrine")
	if a.Release() != 1 || a.SigningID() == b.SigningID() {
		t.Fatal("apps must have their own signing keys")
	}
	// Publish r1 as a catalogue, then check later packs against it.
	key := mustKey(t)
	out := filepath.Join(dir, "c1")
	if err := build(filepath.Join(dir, "r1"), out, ".", 1); err != nil {
		t.Fatal(err)
	}
	signPartial(t, key, out)
	if err := finish(out); err != nil {
		t.Fatal(err)
	}
	src, err := appcatalog.OpenBundle(filepath.Join(out, "trust.json"), "")
	if err != nil || len(src.Current().Apps) != 2 {
		t.Fatal("catalogue of packed apps not accepted", err)
	}
	prev := filepath.Join(out, "catalog.json")
	if err := pack(apps, seed, filepath.Join(dir, "r2"), prev); err != nil {
		t.Fatal("unchanged apps refused:", err)
	}
	writeApp(t, apps, "tide", "1", "<p>two")
	if err := pack(apps, seed, filepath.Join(dir, "r3"), prev); err == nil || !strings.Contains(err.Error(), "raise release") {
		t.Fatal("changed content at the same release accepted:", err)
	}
	writeApp(t, apps, "tide", "2", "<p>two")
	if err := pack(apps, seed, filepath.Join(dir, "r4"), prev); err != nil {
		t.Fatal(err)
	}
	if read("r4/tide.ombrine").SigningID() != a.SigningID() {
		t.Fatal("the signing key changed between releases")
	}
	other := filepath.Join(dir, "other-seed")
	if err := newSeed(other); err != nil {
		t.Fatal(err)
	}
	if err := pack(apps, other, filepath.Join(dir, "r5"), prev); err == nil || !strings.Contains(err.Error(), "wrong seed") {
		t.Fatal("a different seed accepted:", err)
	}
}

// Hostile app sources fail before they are loaded: an icon declaring a
// huge image, and files beyond the package limits. Adapted from the
// reproductions by Codex (GPT-6.1 Sol) in the review of this tool.
func TestPackBoundsInput(t *testing.T) {
	dir := t.TempDir()
	var buf strings.Builder
	img := image.NewGray(image.Rect(0, 0, 4096, 4096))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(dir, "big.png")
	if err := os.WriteFile(icon, []byte(buf.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readIcon(icon); err == nil {
		t.Fatal("accepted a 4096x4096 icon")
	}
	files := filepath.Join(dir, "files")
	if err := os.MkdirAll(files, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(files, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(widgets.MaxFileBytes + 1); err != nil { // sparse
		t.Fatal(err)
	}
	f.Close()
	if _, err = readFiles(files); err == nil {
		t.Fatal("read a file over the package limit")
	}
}

// An app's listing.jpg goes into the catalogue unchanged; a missing one is
// not an error, and one the browser would refuse is refused here.
func TestListingIcon(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, w, h, q int) string {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: q}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if s, err := readListingIcon(filepath.Join(dir, "none.jpg")); s != "" || err != nil {
		t.Fatal("missing listing icon:", s, err)
	}
	p := write("ok.jpg", 80, 80, 80)
	raw, _ := os.ReadFile(p)
	if s, err := readListingIcon(p); err != nil || s != base64.StdEncoding.EncodeToString(raw) {
		t.Fatal("valid listing icon changed or refused:", err)
	}
	for _, p := range []string{write("wide.jpg", 80, 64, 80), write("tiny.jpg", 16, 16, 80), write("big.jpg", 4096, 4096, 10)} {
		if _, err := readListingIcon(p); err == nil {
			t.Fatal("accepted", p)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "junk.jpg"), []byte("not a jpeg"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readListingIcon(filepath.Join(dir, "junk.jpg")); err == nil {
		t.Fatal("accepted junk")
	}
}
