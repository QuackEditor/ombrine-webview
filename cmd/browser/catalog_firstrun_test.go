package main

import (
	"testing"

	"browser/internal/appcatalog"
)

func TestIOSFirstRunWithOfficialCatalogue(t *testing.T) {
	official, err := appcatalog.OpenOfficial(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !iosFirstRun(false, official) || !iosFirstRun(false, nil) {
		t.Fatal("a regular profile without a bundled catalogue must get the first-run welcome")
	}
	if iosFirstRun(true, nil) {
		t.Fatal("private profiles have no first run")
	}
}
