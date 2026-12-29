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
	} else if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if i := strings.Index(p, "zoneinfo/"); i >= 0 {
			name = p[i+len("zoneinfo/"):]
		}
	}
	if len(name) > 64 || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return ""
	}
	return name
}
