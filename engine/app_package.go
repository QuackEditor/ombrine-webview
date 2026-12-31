package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	htmltemplate "html/template"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"

	"browser/internal/i18n"
	"browser/internal/widgetid"
	"browser/profile"
	"browser/profile/widgets"
)

type packageReview struct {
	Name, Path, Digest string
	Size               int
}

func readLibraryFile(path string, limit int) ([]byte, error) {
	path = expandUserPath(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return nil, os.ErrInvalid
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(data) > limit {
		return nil, widgets.ErrLimit
	}
	return data, err
}

func reviewAppPackage(s *widgets.Store, d *wgPage, path, digest string, install bool) widgetid.ID {
	data, err := readLibraryFile(path, widgets.MaxPackageBytes)
	if err != nil {
		d.Err = i18n.T("library.read_error", "Could not read the app package. Check the file and try again.")
		return ""
	}
	pkg, err := widgets.ReadPackage(data)
	if err != nil {
		d.Err = i18n.T("library.invalid", "Choose a valid offline Ombrine package.")
		return ""
	}
	sum := sha256.Sum256(data)
	current := hex.EncodeToString(sum[:])
	if !install {
		d.Review = &packageReview{Name: pkg.Name(), Path: path, Digest: current, Size: pkg.Size()}
		return ""
	}
	if current != digest {
		d.Err = i18n.T("library.changed", "The package changed. Review it again before installing.")
		return ""
	}
	w, err := s.InstallPackage(pkg)
	if err != nil {
		d.Err = widgetErr(err)
		return ""
	}
	d.Msg = i18n.T("library.installed", "Installed {name}.", "name", w.Name)
	return w.ID
}

func exportPackage(prof *profile.Profile, s *widgets.Store, id widgetid.ID) (string, error) {
	dir, err := bookmarkExportDir(prof, true)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "Ombrine-*.ombrine")
	if err != nil {
		return "", err
	}
	err = errors.Join(s.WritePackage(id, f), f.Close())
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func readAppIcon(path string) ([]byte, error) {
	data, err := readLibraryFile(path, 4<<20)
	if err != nil {
		return nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil, os.ErrInvalid
	}
	var img image.Image
	switch format {
	case "png":
		img, err = png.Decode(bytes.NewReader(data))
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(data))
	default:
		return nil, os.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, profile.FaviconSize, profile.FaviconSize))
	side := min(cfg.Width, cfg.Height)
	x, y := (cfg.Width-side)/2, (cfg.Height-side)/2
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, image.Rect(x, y, x+side, y+side), draw.Src, nil)
	return dst.Pix, nil
}

func libraryThumbnail(data []byte) htmltemplate.URL {
	if len(data) == 0 {
		return ""
	}
	return htmltemplate.URL("data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data))
}

// A chooser reply belongs only to the requesting library document. The
// native dialog may outlive that document. Selecting a package only reviews it.
func (p *Page) chooseLibraryFile(id widgetid.ID) {
	ds := p.cur
	if ds == nil || !ds.channelOK() || ds.ipage.name != "apps" {
		return
	}
	p.cfg.PickAppFile(id != "", func(path string) {
		if path == "" {
			return
		}
		p.post("user-interaction", func() {
			if p.cur != ds || !ds.channelOK() || ds.ipage.name != "apps" {
				return
			}
			q := url.Values{"do": {"review"}, "path": {path}}
			if id != "" {
				q.Set("do", "icon")
				q.Set("id", string(id))
			}
			ds.ipageRun(q, false, nil)
		})
	})
}
