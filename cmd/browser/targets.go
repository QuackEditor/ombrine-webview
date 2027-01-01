package main

import (
	"os"
	"strings"
)

// maxStartTargets bounds the tabs opened from the command line (as many
// as a hand-off to a running instance carries, maxHandoffURLs).
const maxStartTargets = 32

// splitTargets turns the command-line arguments into what to open: each
// argument on its own when there are several and every one is a URL or
// an existing file (as in Firefox and Chromium: one tab each), else all
// of them joined by spaces, a single address or search ("ombrine cheap
// flights lisbon"). At most maxStartTargets.
func splitTargets(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	if len(args) > 1 {
		all := true
		for _, a := range args {
			if !urlLike(a) {
				all = false
				break
			}
		}
		if all {
			if len(args) > maxStartTargets {
				args = args[:maxStartTargets]
			}
			return append([]string(nil), args...)
		}
	}
	return []string{strings.Join(args, " ")}
}

// urlLike reports whether a is an address rather than a search word: a
// URL with a scheme ("https://", "about:", "file:"), an existing file,
// or a host name with dots and an optional port and path
// ("example.com", "localhost:8080/x" has no dots but a port).
func urlLike(a string) bool {
	if a == "" || strings.ContainsAny(a, " \t\r\n") {
		return false
	}
	low := strings.ToLower(a)
	for _, p := range [...]string{"http://", "https://", "file:", "about:", "data:", "view-source:"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	if fi, err := os.Stat(a); err == nil && fi.Mode().IsRegular() {
		return true
	}
	host := a
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	port := false
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		p := host[i+1:]
		if p == "" || len(p) > 5 || strings.Trim(p, "0123456789") != "" {
			return false
		}
		host, port = host[:i], true
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 && !(port && host == "localhost") {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.Trim(strings.ToLower(l), "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	// (a dotted word ending in digits only, as "1.5", is a number)
	return strings.Trim(labels[len(labels)-1], "0123456789") != "" || len(labels) == 4 || port
}
