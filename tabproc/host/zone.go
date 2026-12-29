package host

import (
	"os"
	"path/filepath"
	"strings"
)

// zoneName is the browser's IANA time zone name, for the tab (whose
// sandbox sets TZ=UTC on Linux and macOS): TZ, else the zone
// /etc/localtime links to; "" if neither names one (Windows: the tab
// reads the system's zone itself).
func zoneName() string {
	name := ""
	if tz := os.Getenv("TZ"); tz != "" {
		name = strings.TrimPrefix(tz, ":")
	} else {
		// The first link names the zone on Linux and macOS; resolved to
		// the end, macOS gives zoneinfo.default/, which zoneFromPath also
		// takes.
		if p, err := os.Readlink("/etc/localtime"); err == nil {
			name = zoneFromPath(p)
		}
		if name == "" {
			if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
				name = zoneFromPath(p)
			}
		}
	}
	if len(name) > 64 || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return ""
	}
	return name
}

// zoneFromPath: the zone name after a zoneinfo directory in a path
// ("" if there is none).
func zoneFromPath(p string) string {
	for _, dir := range []string{"zoneinfo/", "zoneinfo.default/"} {
		if i := strings.LastIndex(p, dir); i >= 0 {
			return p[i+len(dir):]
		}
	}
	return ""
}
