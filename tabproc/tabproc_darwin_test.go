//go:build darwin && !ios && !nogpu

package tabproc

import (
	"os"
	"testing"

	"browser/platform/helper"
)

// socketDenied: the errors of a connection attempt from a tab process;
// the Seatbelt profile denies network access (EPERM).
var socketDenied = []string{"errno 1"}

// reducedHasNetwork: macOS has no reduced sandbox (start skips it).
const reducedHasNetwork = false

// profileDenied: the profile refuses reading the user's files (EPERM).
func profileDenied(err error) bool { return os.IsPermission(err) }

// probeHome: the escape probes try the user's home directory.
func probeHome(t *testing.T) string { return os.Getenv("HOME") }

func checkProbes(res []uint32, reduced bool) []string { return helper.CheckDarwinProbes(res) }
