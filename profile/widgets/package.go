package widgets

import (
	"archive/zip"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"

	"browser/internal/widgetid"
	"browser/internal/ziplimit"
)

// Packages carry offline source and the user-selected icon. Version 2 signs releases.
// Installation identity, storage, tests and preview images stay local.
const MaxPackageBytes = 24 << 20

type packageHeader struct {
	Version int    `json:"version"`
	Kind    Kind   `json:"kind"`
	Name    string `json:"name"`
	Icon    []byte `json:"icon,omitempty"`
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

func (s *Store) WritePackage(id widgetid.ID, dst io.Writer) error {
	header, source, err := s.signedSource(id)
	if err != nil {
		return err
	}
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
	for _, path := range slices.Sorted(maps.Keys(source.Write)) {
		if err = put("files/"+path, source.Write[path]); err != nil {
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
			if err != nil || json.Unmarshal(data, &p.header) != nil || (p.header.Version != 1 && p.header.Version != 2) || p.header.Kind != Offline || p.header.Name == "" || CleanName(p.header.Name) != p.header.Name || len(p.header.Icon) != 0 && len(p.header.Icon) != IconBytes {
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
		if json.Unmarshal(data, &m) != nil || m.Kind != "" && m.Kind != Offline || len(m.Servers) > 0 || m.Start != "" && len(p.files[m.Start]) == 0 {
			return nil, zip.ErrFormat
		}
	}
	if err := fileDirClash(p.files); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Store) InstallPackage(p *Package) (Widget, error) {
	if p == nil || (p.header.Version != 1 && p.header.Version != 2) {
		return Widget{}, zip.ErrFormat
	}
	return s.add(widgetid.NewLocal(), p.Name(), Offline, nil, Imported, "", &Change{Write: p.files, Author: "import", packageInfo: p.header.packageInfo}, p.header.Icon)
}
