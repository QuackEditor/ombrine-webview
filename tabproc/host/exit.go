package host

import "fmt"

// ExitReason is why a tab process ended.
type ExitReason int

const (
	ExitRunning   ExitReason = iota // not ended
	ExitClosed                      // Close
	ExitKilled                      // Kill (a hung or unwanted tab)
	ExitViolation                   // it broke the protocol: the browser killed it
	ExitCrashed                     // it ended by itself: crash, out of memory, sandbox kill
)

func (r ExitReason) String() string {
	switch r {
	case ExitClosed:
		return "closed"
	case ExitKilled:
		return "killed"
	case ExitViolation:
		return "protocol violation"
	case ExitCrashed:
		return "crashed"
	}
	return "running"
}

// Exit describes how a tab process ended.
type Exit struct {
	Reason ExitReason
	Err    error  // the first error the browser saw
	Code   int    // exit code; -1 if a signal ended it
	Status string // the operating system's description ("signal: segmentation fault", "exit status 2")
	// URL is the last top-level document the browser committed for the
	// tab ("" if none): what a reload after a crash opens (the browser's
	// record, never the tab's word).
	URL string
}

func (e Exit) String() string {
	if e.Status != "" {
		return fmt.Sprintf("%s (%s): %v", e.Reason, e.Status, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.Reason, e.Err)
}
