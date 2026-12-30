package mpris

// The artwork (mpris:artUrl): MPRIS takes a URI, so the player writes
// the browser's PNG (osmedia.Session.Artwork, never the site's file) to
// a file of its own in a directory only the user can read
// ($XDG_RUNTIME_DIR/ombrine-media, else the user cache directory),
// named after its content so desktops that cache by URL see a change.
// The previous file goes when another replaces it, and the last one
// when the player closes.

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"browser/internal/brand"
)

// maxArtBytes bounds the PNG written (the browser's are at most
// osmedia.MaxArtworkPNG).
const maxArtBytes = 1 << 20

type artFile struct {
	mu     sync.Mutex
	sum    [32]byte
	path   string // the file written last ("": none)
	closed bool   // the player closed: no more files
}

// artDir is where artwork files go ("": nowhere usable).
func artDir() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" || !filepath.IsAbs(base) {
		c, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		base = c
	}
	dir := filepath.Join(base, strings.ToLower(brand.Name)+"-media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o077 != 0 {
		return "" // a link, or readable by others: not ours to use
	}
	return dir
}

// artURL is the file URL of png ("" for none), written if new.
func (p *Player) artURL(png []byte) string {
	if len(png) == 0 || len(png) > maxArtBytes {
		return ""
	}
	sum := sha256.Sum256(png)
	a := &p.art
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return ""
	}
	if a.path != "" && sum == a.sum {
		return fileURL(a.path)
	}
	dir := artDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, fmt.Sprintf("%s-%x.png", strings.TrimPrefix(p.name, "org.mpris.MediaPlayer2.ombrine."), sum[:8]))
	tmp := path + ".part"
	if err := os.WriteFile(tmp, png, 0o600); err != nil {
		os.Remove(tmp)
		return ""
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return ""
	}
	if a.path != "" && a.path != path {
		os.Remove(a.path)
	}
	a.sum, a.path = sum, path
	return fileURL(path)
}

// removeArt removes the last artwork file (Close).
func (p *Player) removeArt() {
	a := &p.art
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	if a.path != "" {
		os.Remove(a.path)
		a.path = ""
	}
}

func fileURL(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }
