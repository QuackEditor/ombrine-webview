//go:build windows && !nogpu

package tabproc

import (
	"os"
	"path/filepath"
	"testing"

	"browser/platform/helper"
)

// probeHome: a directory holding secret.txt, as the escape probes want
// (an AppContainer reaches none of the user's own directories).
func probeHome(t *testing.T) string {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// socketDenied: the errors of a connection attempt from a tab process.
// An AppContainer without network capabilities fails socket() with
// WSASYSCALLFAILURE, or the connection with WSAEACCES, or drops it
// (loopback isolation): a timeout (WSAETIMEDOUT).
var socketDenied = []string{"errno 10107", "errno 10013", "errno 10060", "timeout"}

// reducedHasNetwork: the reduced sandbox (no AppContainer) keeps network
// access; tabs never use it (they require the full one).
const reducedHasNetwork = true

// profileDenied: an AppContainer gets ERROR_ACCESS_DENIED for the user's
// files (any other error proves nothing).
func profileDenied(err error) bool { return os.IsPermission(err) }

func checkProbes(res []uint32, reduced bool) []string { return helper.CheckWinProbes(res, reduced) }
