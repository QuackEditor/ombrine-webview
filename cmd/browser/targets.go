package main

import (
	"os"
	"path/filepath"
	"strings"

	"browser/netload"
	"browser/ui"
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

// urlLike reports whether a is an address rather than a search word:
// an existing file, or what the address bar takes for a URL without a
// lookup (ui.ClassifyInput) with an http, https or file scheme, the
// schemes a launch hands over as addresses (ui.OpenExternal). Names
// the address bar would look up first ("intranet.corp", "node.js") are
// words of a search.
func urlLike(a string) bool {
	if a == "" {
		return false
	}
	if fi, err := os.Stat(a); err == nil && fi.Mode().IsRegular() {
		return true
	}
	if strings.ContainsAny(a, " \t\r\n") {
		return false
	}
	c := ui.ClassifyInput(a)
	if c.Kind != ui.InputURL {
		return false
	}
	low := strings.ToLower(c.URL)
	return strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file:")
}

// targetURL turns a command-line target into what a hand-off or an
// extra tab takes: an existing file becomes a file: URL (resolved
// against this process's directory), anything else stays as given.
func targetURL(target string) string {
	if fi, err := os.Stat(target); err == nil && fi.Mode().IsRegular() {
		if abs, err := filepath.Abs(target); err == nil {
			return netload.FilePathToURL(abs)
		}
	}
	return target
}
