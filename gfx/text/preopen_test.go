package text

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

// Faces of preopened files load after their directory became unreadable
// (as in a tab process that may no longer open files).
func TestKeepFontFilesOpen(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any directory")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Preopen.ttf")
	if err := os.WriteFile(path, goregular.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	db := newFontDB(hostFontOS(), []string{dir})
	if n := db.KeepFontFilesOpen(); n < 1 {
		t.Fatalf("kept %d files", n)
	}
	// resolved: dir with symbolic links resolved (a temporary directory
	// can sit behind one); the scan and the preopened map use such paths
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		preopenMu.Lock()
		defer preopenMu.Unlock()
		for p, f := range preopened {
			if filepath.Dir(p) == resolved {
				f.Close()
				delete(preopened, p)
			}
		}
	})
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := os.Open(path); err == nil {
		t.Skip("the directory is still readable")
	}
	var e *faceEntry
	for _, x := range db.entries {
		if filepath.Dir(x.path) == resolved || filepath.Dir(x.path) == dir {
			e = x
		}
	}
	if e == nil {
		t.Fatal("font not indexed")
	}
	b, _, _, err := readFaceData(e)
	if err != nil || len(b) != len(goregular.TTF) {
		t.Fatalf("read %d bytes: %v", len(b), err)
	}
	r, size, c, err := entryReader(e)
	if err != nil || size != int64(len(goregular.TTF)) {
		t.Fatalf("entryReader: %d %v", size, err)
	}
	var head [4]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if _, _, _, err := readFaceData(e); err != nil {
		t.Fatalf("after Close: %v", err) // Close leaves the shared descriptor open
	}
}
