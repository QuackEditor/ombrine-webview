package host

import (
	"os"
	"testing"

	"browser/netload"
)

// TestProcessMemoryAfterExit: a live tab process reports its memory; an
// exited one reports none, even when its PID names a live process (PID
// reuse modelled by pointing it at this process).
func TestProcessMemoryAfterExit(t *testing.T) {
	skipUnavailable(t)
	tab, err := Start(Options{W: 200, H: 100, Loader: netload.NewLoader(), Stderr: os.Stderr})
	if err != nil {
		t.Fatal(err)
	}
	n, ok := tab.ProcessMemory()
	if !ok || n <= 0 {
		t.Fatalf("live tab: %d %v", n, ok)
	}
	t.Logf("idle tab process: %d MB", n>>20)
	// Shared memory the tab maps itself counts in full: the figure is
	// anonymous plus shared, with nothing taken off for the frame
	// reservation.
	anon, shmem, sok := tab.rssStatus()
	if !sok || n != anon+shmem {
		t.Fatalf("ProcessMemory %d, anonymous %d + shared %d (ok %v)", n, anon, shmem, sok)
	}
	tab.Close()
	<-tab.Done()
	tab.proc.Pid = os.Getpid()
	if n, ok := tab.ProcessMemory(); ok {
		t.Fatalf("exited tab counted %d bytes of another process", n)
	}
}
