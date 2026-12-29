//go:build linux || (darwin && !ios && !nogpu)

package sandbox

import (
	"os"
	"path/filepath"
	"strings"

	"browser/gfx/text"
)

// fontDirs returns the existing font directories, with the glob entries
// of text.DefaultFontDirs (macOS MobileAsset fonts) expanded: sandbox
// rules take literal paths.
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

func fontDirs(extra ...string) []string {
	var out []string
	add := func(dir string) {
		if len(out) >= maxFontDirs {
			return
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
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
