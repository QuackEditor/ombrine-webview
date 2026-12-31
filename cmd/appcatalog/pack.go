package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"browser/internal/appcatalog"
	"browser/internal/updates"
	"browser/internal/widgetid"
	"browser/profile/widgets"
)

// The library's app signing keys. Every package release is signed with
// an Ed25519 key of its own app (profile/widgets); a later release must
// use the same key. Rather than one key file per app, the owner keeps one
// 32-byte seed offline (next to the release keystore) and each app's key
// is derived from it and the app's short name.
const appKeyDomain = "Ombrine app signing key v1\n"

func appSeed(master []byte, slug string) []byte {
	m := hmac.New(sha256.New, master)
	m.Write([]byte(appKeyDomain + slug))
	return m.Sum(nil)
}

// newSeed writes a new random seed to path, never overwriting a file.
func newSeed(path string) error {
	if path == "" {
		return errors.New("provide -out")
	}
	seed := make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(seed)
	return errors.Join(err, f.Close())
}

func readSeed(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) != 32 {
		return nil, errors.New("the seed file must hold exactly 32 bytes (appcatalog seed)")
	}
	return b, nil
}

// appMeta is apps/<slug>/app.json. Release must increase whenever the
// files, name or icon change.
type appMeta struct {
	Name        string `json:"name"`
	Release     int    `json:"release"`
	Category    string `json:"category,omitempty"`
	Publisher   string `json:"publisher"`
	Description string `json:"description"`
}

var categoryOrder = []string{"creative", "productivity", "games", ""}

// pack builds a signed package for every apps/<slug> (app.json, icon.png
// of 32x32 pixels, and the packaged files under files/) into the new
// directory out, with the listings.json that build reads. prev, if set,
// is the last published catalog.json: a release number may not go back,
// nor be reused for different content.
func pack(appsDir, seedPath, out, prev string) error {
	if appsDir == "" || seedPath == "" || out == "" {
		return errors.New("provide -apps, -seed and -out")
	}
	master, err := readSeed(seedPath)
	if err != nil {
		return err
	}
	published := map[string]appcatalog.Entry{}
	if prev != "" {
		raw, err := os.ReadFile(prev)
		if err != nil {
			return err
		}
		var c appcatalog.Catalog
		if !updates.DecodeMetadata(raw, &c) {
			return fmt.Errorf("%s is not a catalogue", prev)
		}
		for _, e := range c.Apps {
			published[e.Slug] = e
		}
	}
	dirs, err := os.ReadDir(appsDir)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("output must be a new directory")
	}
	if err = os.Mkdir(out, 0755); err != nil {
		return err
	}
	type built struct {
		listing
		name string
	}
	var list []built
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		slug := d.Name()
		if !widgetid.ValidShortName(slug) {
			return fmt.Errorf("%s: not a valid short name", slug)
		}
		dir := filepath.Join(appsDir, slug)
		var m appMeta
		raw, err := os.ReadFile(filepath.Join(dir, "app.json"))
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&m); err != nil {
			return fmt.Errorf("%s/app.json: %w", slug, err)
		}
		if !slices.Contains(categoryOrder, m.Category) {
			return fmt.Errorf("%s: unknown category %q", slug, m.Category)
		}
		icon, listingIcon, err := readIcon(filepath.Join(dir, "icon.png"))
		if err != nil {
			return fmt.Errorf("%s/icon.png: %w", slug, err)
		}
		files, err := readFiles(filepath.Join(dir, "files"))
		if err != nil {
			return fmt.Errorf("%s/files: %w", slug, err)
		}
		var buf bytes.Buffer
		if err = widgets.BuildPackage(m.Name, icon, files, appSeed(master, slug), m.Release, &buf); err != nil {
			return fmt.Errorf("%s: %w", slug, err)
		}
		pkg, err := widgets.ReadPackage(buf.Bytes())
		if err != nil {
			return fmt.Errorf("%s: the built package does not read back: %w", slug, err)
		}
		if e, ok := published[slug]; ok {
			digest := updates.Digest(buf.Bytes())
			switch {
			case e.SigningID != pkg.SigningID():
				return fmt.Errorf("%s: signing key differs from the published release (wrong seed?)", slug)
			case m.Release < e.Release:
				return fmt.Errorf("%s: release %d is older than the published %d", slug, m.Release, e.Release)
			case m.Release == e.Release && digest != e.Digest:
				return fmt.Errorf("%s: content changed: raise release above %d in app.json", slug, e.Release)
			}
		}
		if err = os.WriteFile(filepath.Join(out, slug+".ombrine"), buf.Bytes(), 0644); err != nil {
			return err
		}
		list = append(list, built{listing{Slug: slug, Publisher: m.Publisher, Description: m.Description, Category: m.Category, Icon: listingIcon}, m.Name})
	}
	if len(list) == 0 {
		return errors.New("no apps found")
	}
	slices.SortStableFunc(list, func(a, b built) int {
		if d := slices.Index(categoryOrder, a.Category) - slices.Index(categoryOrder, b.Category); d != 0 {
			return d
		}
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
	listings := make([]listing, len(list))
	for i, b := range list {
		listings[i] = b.listing
	}
	raw, err := json.MarshalIndent(listings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "listings.json"), raw, 0644)
}

// readIcon decodes a 32x32 PNG into the package's RGBA icon and the
// catalogue's listing icon (a base64 JPEG of it at 64x64, at most 4096
// bytes, on white since JPEG has no alpha).
func readIcon(path string) ([]byte, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, "", err
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		return nil, "", errors.New("must be 32x32 pixels")
	}
	rgba := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	big := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(big, big.Bounds(), image.White, image.Point{}, draw.Src)
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := rgba.NRGBAAt(x/2, y/2)
			draw.Draw(big, image.Rect(x, y, x+1, y+1), &image.Uniform{c}, image.Point{}, draw.Over)
		}
	}
	for q := 90; q >= 30; q -= 10 {
		var buf bytes.Buffer
		if err = jpeg.Encode(&buf, big, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if buf.Len() <= 4096 {
			return rgba.Pix, base64.StdEncoding.EncodeToString(buf.Bytes()), nil
		}
	}
	return nil, "", errors.New("too detailed for a 4 KiB listing icon")
}

// readFiles reads every regular file under dir, keyed by its slash path.
func readFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !widgets.ValidPath(rel) {
			return fmt.Errorf("%s: file names use only A-Z a-z 0-9 . _ - /", rel)
		}
		if len(files) >= widgets.MaxFiles {
			return widgets.ErrLimit
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = b
		return nil
	})
	return files, err
}
