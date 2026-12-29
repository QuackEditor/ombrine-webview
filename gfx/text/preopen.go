package text

import (
	"io"
	"os"
	"sync"
)

// Font files opened ahead (KeepFontFilesOpen): a sandboxed tab process
// on Android may not open files once it is locked down (no Landlock or
// mount namespace there confines paths, so its seccomp filter refuses
// every open), so it scans the system fonts and opens every font file
// before. Later loads read through those descriptors instead of opening
// the path again. Elsewhere the table stays empty and fonts open as
// before.

// maxPreopenedFonts bounds the descriptors kept open.
const maxPreopenedFonts = 4096

var (
	preopenMu sync.RWMutex
	preopened map[string]*os.File // real path -> descriptor, for the process lifetime
)

// fontFile is what loading a font needs of a file.
type fontFile interface {
	io.Reader
	io.ReaderAt
	io.Closer
	Stat() (os.FileInfo, error)
}

// sharedFontFile reads a preopened descriptor with its own offset (pread
// only), and Close leaves the descriptor open.
type sharedFontFile struct {
	f   *os.File
	off int64
}

func (s *sharedFontFile) Read(p []byte) (int, error) {
	n, err := s.f.ReadAt(p, s.off)
	s.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}
func (s *sharedFontFile) ReadAt(p []byte, off int64) (int, error) { return s.f.ReadAt(p, off) }
func (s *sharedFontFile) Close() error                            { return nil }
func (s *sharedFontFile) Stat() (os.FileInfo, error)              { return s.f.Stat() }

// openFontFile opens a system font file: its preopened descriptor if
// there is one, else the path.
func openFontFile(path string) (fontFile, error) {
	preopenMu.RLock()
	f := preopened[path]
	preopenMu.RUnlock()
	if f != nil {
		return &sharedFontFile{f: f}, nil
	}
	return os.Open(path)
}

// KeepFontFilesOpen indexes db's system fonts now and keeps every font
// file it found open for the rest of the process, so that faces load
// without opening a path again. It returns the number of files kept.
func (db *FontDB) KeepFontFilesOpen() int {
	db.mu.Lock()
	db.ensureScanned()
	var paths []string
	seen := map[string]bool{}
	for _, e := range db.entries {
		if e.path != "" && !seen[e.path] {
			seen[e.path] = true
			paths = append(paths, e.path)
		}
	}
	db.mu.Unlock()
	preopenMu.Lock()
	defer preopenMu.Unlock()
	if preopened == nil {
		preopened = map[string]*os.File{}
	}
	for _, p := range paths {
		if len(preopened) >= maxPreopenedFonts {
			break
		}
		if preopened[p] != nil {
			continue
		}
		if f, err := os.Open(p); err == nil {
			preopened[p] = f
		}
	}
	return len(preopened)
}
