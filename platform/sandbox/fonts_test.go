//go:build linux || (darwin && !ios && !nogpu)

package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// A user font directory that is a symbolic link to the home directory
// or to / is not granted (the tab could read every file there); a
// real one, or a link to a fonts folder elsewhere, is.
func TestFontDirsRejectWideLinks(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	dotfiles := filepath.Join(base, "dotfiles", "fonts")
	for _, d := range []string{home, dotfiles} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	var wideHome, wideRoot, good string
	if runtime.GOOS == "darwin" {
		lib := filepath.Join(home, "Library")
		os.MkdirAll(lib, 0o755)
		wideHome = filepath.Join(lib, "Fonts")
		good = filepath.Join(home, ".fonts") // not a macOS font directory: checked through safeFontRoot only
	} else {
		share := filepath.Join(home, ".local", "share")
		os.MkdirAll(share, 0o755)
		wideHome = filepath.Join(home, ".fonts")
		wideRoot = filepath.Join(share, "fonts")
	}
	link := func(target, name string) {
		if name == "" {
			return
		}
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	link(home, wideHome)
	link("/", wideRoot)
	dirs := fontDirs()
	for _, bad := range []string{wideHome, wideRoot} {
		if bad != "" && slices.Contains(dirs, bad) {
			t.Errorf("%s (a link to a wide directory) granted: %q", bad, dirs)
		}
	}

	h := realHome()
	cases := map[string]bool{}
	if good == "" {
		good = filepath.Join(base, "fonts-link")
	}
	link(dotfiles, good)
	cases[good] = true
	cases[dotfiles] = true
	cases[wideHome] = false
	cases["/"] = false
	cases["/usr"] = false
	cases[filepath.Dir(home)] = false // above home
	cases[filepath.Join(base, "missing")] = false
	for dir, want := range cases {
		if got := safeFontRoot(dir, h); got != want {
			t.Errorf("safeFontRoot(%s) = %v, want %v", dir, got, want)
		}
	}
	if runtime.GOOS == "linux" {
		os.Symlink(dotfiles, wideRoot+"2")
		if !slices.Contains(fontDirs(wideRoot+"2"), wideRoot+"2") {
			t.Error("a link to a fonts folder elsewhere was refused")
		}
	}
}
