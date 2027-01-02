//go:build (windows || (darwin && !ios)) && !nogpu

package host

import (
	"os"
	"testing"

	"browser/netload"
)

func TestProcessMemoryWithSparseFrameReservation(t *testing.T) {
	skipUnavailable(t)
	const reservation = 256 << 20
	tab, err := Start(Options{W: 200, H: 100, Shm: reservation, Loader: netload.NewLoader(), Stderr: os.Stderr})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tab.Close)

	// A tab with a small viewport faults in only a small fraction of the
	// shared mapping. Its working set should still include the tab itself.
	if n, ok := tab.ProcessMemory(); !ok || n <= 0 || n >= reservation {
		t.Fatalf("idle tab resident memory = %d bytes, available = %v, reservation = %d bytes", n, ok, reservation)
	}

	tab.Close()
	tab.proc.Pid = os.Getpid()
	if n, ok := tab.ProcessMemory(); ok {
		t.Fatalf("exited tab counted %d bytes of another process", n)
	}
}
