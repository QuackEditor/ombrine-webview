package widgets

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"

	"browser/internal/widgetid"
	"browser/internal/ziplimit"
)

// Packages carry the app source, kind, servers and icon. Version 3 signs releases (releases.go).
// Installation identity, storage, tests and preview images stay local.
const MaxPackageBytes = 24 << 20

type packageHeader struct {
	Version int      `json:"version"`
	Kind    Kind     `json:"kind"`
	Servers []string `json:"servers,omitempty"`
	Name    string   `json:"name"`
	Icon    []byte   `json:"icon,omitempty"`
	packageInfo
	Signature []byte `json:"signature,omitempty"`
}

type Package struct {
	header packageHeader
	files  map[string][]byte
	size   int
}

func (p *Package) Name() string { return p.header.Name }
func (p *Package) Size() int    { return p.size }
func (p *Package) Kind() Kind {
	if p == nil || p.header.Kind == "" {
		return Offline
	}
	return p.header.Kind
}
func (p *Package) Servers() []string {
	if p == nil {
		return nil
	}
	return append([]string(nil), p.header.Servers...)
}

func (s *Store) WritePackage(id widgetid.ID, dst io.Writer) error {
	header, source, err := s.signedSource(id)
	if err != nil {
		return err
	}
	return writePackage(header, source.Write, dst)
}

// BuildPackage writes a signed offline package (format 3) of files, named
// name with the 32x32 RGBA icon (or none), as release number release of
// the app whose signing key is key (a raw P-384 private key). It is what
// cmd/appcatalog pack uses to build library packages from reviewed source
// outside any profile; the result is checked with ReadPackage.
func BuildPackage(name string, icon []byte, files map[string][]byte, key []byte, release int, dst io.Writer) error {
	return BuildRelease(Offline, nil, name, icon, files, key, release, dst)
}

// BuildRelease writes a signed package of either kind. Online packages
// carry the approved https:// and wss:// servers; offline packages carry
// none.
func BuildRelease(kind Kind, servers []string, name string, icon []byte, files map[string][]byte, key []byte, release int, dst io.Writer) error {
	if kind == "" {
		kind = Offline
	}
	if err := validKind(kind, servers); err != nil {
		return err
	}
	if name == "" || CleanName(name) != name || len(icon) != 0 && len(icon) != IconBytes || len(key) != SigningKeyBytes || release <= 0 || len(files) > MaxFiles || len(files["index.html"]) == 0 {
		return ErrLimit
	}
	total := 0
	for path, data := range files {
		if !ValidPath(path) {
			return ErrBadPath
		}
		if len(data) > MaxFileBytes || len(data) > MaxTotalBytes-total {
			return ErrLimit
		}
		total += len(data)
	}
	if err := fileDirClash(files); err != nil {
		return err
	}
	h := packageHeader{Kind: kind, Servers: append([]string(nil), servers...), Name: name, Icon: bytes.Clone(icon)}
	h.Release = release
	if err := signRelease(&h, files, key); err != nil {
		return err
	}
	return writePackage(h, files, dst)
}

func writePackage(header packageHeader, files map[string][]byte, dst io.Writer) error {
	meta, err := json.Marshal(header)
	if err != nil {
		return err
	}
	z := zip.NewWriter(dst)
	// Store uncompressed so highly repetitive assets round-trip under ziplimit.
	put := func(path string, data []byte) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err = put("ombrine.json", meta); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if err = put("files/"+path, files[path]); err != nil {
			return err
		}
	}
	return z.Close()
}

func ReadPackage(raw []byte) (*Package, error) {
	if len(raw) > MaxPackageBytes {
		return nil, ErrLimit
	}
	entries, err := ziplimit.Open(raw)
	if err != nil || len(entries) > MaxFiles+1 {
		return nil, zip.ErrFormat
	}
	p := &Package{files: make(map[string][]byte)}
	for _, entry := range entries {
		if entry.Name == "ombrine.json" {
			if p.header.Version != 0 || entry.UncompressedSize64 > 16384 {
				return nil, zip.ErrFormat
			}
			data, err := ziplimit.Read(entry)
			if err != nil || json.Unmarshal(data, &p.header) != nil || (p.header.Version != 1 && p.header.Version != signedVersion) || p.header.Name == "" || CleanName(p.header.Name) != p.header.Name || len(p.header.Icon) != 0 && len(p.header.Icon) != IconBytes {
				return nil, zip.ErrFormat
			}
			if p.header.Kind == "" {
				p.header.Kind = Offline
			}
			if validKind(p.header.Kind, p.header.Servers) != nil {
				return nil, zip.ErrFormat
			}
			continue
		}
		path, ok := strings.CutPrefix(entry.Name, "files/")
		if !ok || !ValidPath(path) || !entry.Mode().IsRegular() {
			return nil, ErrBadPath
		}
		if _, exists := p.files[path]; exists {
			return nil, ErrBadPath
		}
		if entry.UncompressedSize64 > MaxFileBytes || entry.UncompressedSize64 > uint64(MaxTotalBytes-p.size) {
			return nil, ErrLimit
		}
		data, err := ziplimit.Read(entry)
		if err != nil {
			return nil, err
		}
		p.files[path] = data
		p.size += len(data)
	}
	if len(p.files["index.html"]) == 0 || !p.validSignature() {
		return nil, zip.ErrFormat
	}
	if data, ok := p.files["widget.json"]; ok {
		var m struct {
			Kind    Kind
			Servers []string
			Start   string
		}
		if json.Unmarshal(data, &m) != nil || m.Start != "" && len(p.files[m.Start]) == 0 {
			return nil, zip.ErrFormat
		}
		if m.Kind != "" && m.Kind != p.header.Kind || len(m.Servers) > 0 && !slices.Equal(m.Servers, p.header.Servers) {
			return nil, zip.ErrFormat
		}
	}
	if err := fileDirClash(p.files); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Store) InstallPackage(p *Package) (Widget, error) {
	if p == nil || (p.header.Version != 1 && p.header.Version != signedVersion) {
		return Widget{}, zip.ErrFormat
	}
	return s.add(widgetid.NewLocal(), p.Name(), p.Kind(), p.Servers(), Imported, "", &Change{Write: p.files, Author: "import", packageInfo: p.header.packageInfo}, p.header.Icon)
}
