//go:build linux || (darwin && !ios && !nogpu)

package sandbox

import (
	"os"
	"path/filepath"
	"strings"

	"browser/gfx/text"
)

// fontDirsEnv is the envFontDirs entry for dirs (directories whose
// name holds a newline are left out).
func fontDirsEnv(dirs []string) string {
	var keep []string
	for _, d := range dirs {
		if !strings.Contains(d, "\n") {
			keep = append(keep, d)
		}
	}
	return envFontDirs + "=" + strings.Join(keep, "\n")
}

// fontDirs returns the existing font directories, with the glob entries
// of text.DefaultFontDirs (macOS MobileAsset fonts) expanded: sandbox
// rules take literal paths. Each becomes a recursive read grant, so a
// directory whose real path is too wide (safeFontRoot) is left out.
func fontDirs(extra ...string) []string {
	var out []string
	home := realHome()
	add := func(dir string) {
		if len(out) >= maxFontDirs {
			return
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() && safeFontRoot(dir, home) {
			out = append(out, dir)
		}
	}
	for _, dir := range append(text.DefaultFontDirs(), extra...) {
		if !strings.ContainsAny(dir, "*?[") {
			add(dir)
			continue
		}
		matches, _ := filepath.Glob(dir)
		for _, m := range matches {
			add(m)
		}
	}
	return out
}

// realHome is the user's home directory with its symbolic links
// resolved ("" if unknown).
func realHome() string {
	h, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(h) {
		return ""
	}
	if r, err := filepath.EvalSymlinks(h); err == nil {
		return r
	}
	return filepath.Clean(h)
}

// safeFontRoot reports whether the font directory dir may be granted:
// the sandbox reads it, and everything below it, by its real path
// (symbolic links followed, as bind mounts, Landlock and Seatbelt do).
// A font directory that is a link to the home directory, to a directory
// above it or to a top-level directory such as / or /usr would expose
// files that are not fonts, so its real path must be at least two levels
// deep and neither home nor above it. A link elsewhere (a fonts folder
// kept in a dotfiles repository) is fine.
func safeFontRoot(dir, home string) bool {
	r, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(r) {
		return false
	}
	r = filepath.Clean(r)
	if strings.Count(r, string(filepath.Separator)) < 2 { // "/", "/usr"
		return false
	}
	if home != "" && (r == home || strings.HasPrefix(home, r+string(filepath.Separator))) {
		return false
	}
	return true
}

