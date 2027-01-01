package ui

import (
	"errors"
	"fmt"
	"testing"

	"browser/platform/sandbox"
)

// TestTabSandboxRefusedLowers: a start the system refuses lowers the
// session's level once per level (full, reduced, then the browser
// process), never back up, and a refusal at a level already left
// changes nothing.
func TestTabSandboxRefusedLowers(t *testing.T) {
	s := &tabSandboxState
	s.mu.Lock()
	done, level, why, savedReduced := s.done, s.level, s.why, reducedAvailable
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.done, s.level, s.why, reducedAvailable = done, level, why, savedReduced
		s.mu.Unlock()
	}()
	reducedOK := true
	reducedAvailable = func() error {
		if reducedOK {
			return nil
		}
		return fmt.Errorf("%w: Landlock unavailable", sandbox.ErrUnavailable)
	}
	tabSandboxState.mu.Lock()
	tabSandboxState.done, tabSandboxState.level, tabSandboxState.why = true, sandbox.Full, ""
	tabSandboxState.mu.Unlock()

	refused := fmt.Errorf("sandbox: tab: %w: build root: operation not permitted", sandbox.ErrConfine)
	if !sandbox.Unavailable(refused) || sandbox.Unavailable(errors.New("helper did not become ready")) {
		t.Fatal("sandbox.Unavailable misclassifies")
	}
	tabSandboxRefused(sandbox.Full, refused)
	if l, why := tabSandbox(); l != sandbox.Reduced || why == "" {
		t.Fatalf("after a full refusal: %v %q, want reduced with a reason", l, why)
	}
	if tabSandboxLevel() != sandbox.Reduced {
		t.Fatal("tab processes must require the reduced level now")
	}
	tabSandboxRefused(sandbox.Full, refused) // a late refusal from the old level
	if l, _ := tabSandbox(); l != sandbox.Reduced {
		t.Fatalf("stale refusal changed the level to %v", l)
	}
	reducedOK = false
	tabSandboxRefused(sandbox.Reduced, refused)
	if l, _ := tabSandbox(); l != sandbox.None {
		t.Fatalf("after a reduced refusal: %v, want none", l)
	}
	if tabSandboxStatus() == "" {
		t.Fatal("no settings status without a sandbox")
	}

	// Full refused where the reduced one cannot run either: straight to none.
	tabSandboxState.mu.Lock()
	tabSandboxState.level = sandbox.Full
	tabSandboxState.mu.Unlock()
	tabSandboxRefused(sandbox.Full, refused)
	if l, why := tabSandbox(); l != sandbox.None || why == "" {
		t.Fatalf("got %v %q, want none with a reason", l, why)
	}
}

func TestSandboxWhyStripsPrefixes(t *testing.T) {
	err := fmt.Errorf("%w: Landlock unavailable", sandbox.ErrWeak)
	if got := sandboxWhy(err); got != "Landlock unavailable" {
		t.Fatalf("got %q", got)
	}
}
