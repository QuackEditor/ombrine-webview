package tab

import (
	"os"
	"strings"
	"time"
	_ "time/tzdata" // the sandbox has no zoneinfo
)

// setZone makes the browser's time zone the tab's (Date, Intl), before
// any page runs. A name that is not an IANA zone keeps the tab's.
func setZone(name string) {
	if name == "" || strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return
	}
	time.Local = loc
	os.Setenv("TZ", name) // the JS engine's zone name (js/intl.go)
}
