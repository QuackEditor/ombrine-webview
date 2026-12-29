package host

import "testing"

func TestZoneFromPath(t *testing.T) {
	for p, want := range map[string]string{
		"/usr/share/zoneinfo/Europe/Paris":              "Europe/Paris",
		"../usr/share/zoneinfo/America/New_York":        "America/New_York",
		"/var/db/timezone/zoneinfo/Europe/Paris":        "Europe/Paris", // macOS, first link
		"/usr/share/zoneinfo.default/Europe/Paris":      "Europe/Paris", // macOS, resolved
		"/nix/store/x-tzdata/share/zoneinfo/Asia/Tokyo": "Asia/Tokyo",
		"/etc/localtime": "",
	} {
		if got := zoneFromPath(p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
}
