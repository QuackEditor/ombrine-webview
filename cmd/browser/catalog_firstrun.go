package main

import "browser/internal/appcatalog"

// iosFirstRun reports whether an iOS launch opens the first-run welcome
// (Strict posture, network hold). Only a bundled catalogue, which opens
// Discover instead, skips it; the official catalogue is always present
// on regular profiles and must not.
func iosFirstRun(private bool, catalog *appcatalog.Source) bool {
	return !private && (catalog == nil || !catalog.Bundled())
}
