package engine

import (
	"archive/zip"
	"os"

	"browser/internal/widgetid"
	"browser/profile"
	"browser/profile/widgets"
)

// Export just the editable files, using the browser's download directory.
// An app name is display text and never becomes part of a filesystem path.
func exportAppSource(prof *profile.Profile, s *widgets.Store, id widgetid.ID) (string, error) {
	source, err := s.OfflineSource(id)
	if err != nil {
		return "", err
	}
	dir, err := bookmarkExportDir(prof, true)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "Ombrine-app-*.zip")
	if err != nil {
		return "", err
	}
	done := false
	defer func() {
		if !done {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	archive := zip.NewWriter(f)
	for path, data := range source.Write {
		entry, err := archive.Create(path)
		if err != nil {
			return "", err
		}
		if _, err = entry.Write(data); err != nil {
			return "", err
		}
	}
	if err = archive.Close(); err != nil {
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	done = true
	return f.Name(), nil
}
