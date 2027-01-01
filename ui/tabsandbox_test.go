package ui

import (
	"errors"
	"fmt"
	"testing"

	"browser/internal/widgetid"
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

// TestReducedFallbackOnlyOnLinux: where the reduced sandbox would keep
// the network reachable (Windows) or does not exist (macOS), a refused
// full sandbox fails closed even if the reduced one looks available.
func TestReducedFallbackOnlyOnLinux(t *testing.T) {
	saved := reducedOnDesktop
	reducedOnDesktop = func() bool { return false }
	defer func() { reducedOnDesktop = saved }()
	savedReduced := reducedAvailable
	reducedAvailable = func() error { return nil }
	defer func() { reducedAvailable = savedReduced }()
	full := fmt.Errorf("%w: AppContainer unavailable", sandbox.ErrWeak)
	if l, why := reducedOrNone(full); l != sandbox.None || why != "AppContainer unavailable" {
		t.Fatalf("got %v %q, want none with the full sandbox's reason", l, why)
	}
	reducedOnDesktop = func() bool { return true }
	if l, _ := reducedOrNone(full); l != sandbox.Reduced {
		t.Fatalf("level %v on Linux, want reduced", l)
	}
}

// TestTabSandboxRefusedPicksReduced: with the real check, a full start
// the system refused lowers the session to the reduced sandbox (where
// this system can run it), not to the browser process, even though the
// static checks still say the full one works.
func TestTabSandboxRefusedPicksReduced(t *testing.T) {
	if _, err := sandbox.AvailableExact(sandbox.ReadFonts, sandbox.Reduced); err != nil {
		t.Skip(err)
	}
	s := &tabSandboxState
	s.mu.Lock()
	done, level, why := s.done, s.level, s.why
	s.done, s.level, s.why = true, sandbox.Full, ""
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.done, s.level, s.why = done, level, why
		s.mu.Unlock()
	}()
	tabSandboxRefused(sandbox.Full, fmt.Errorf("sandbox: tab: %w: clone: permission denied", sandbox.ErrConfine))
	if l, _ := tabSandbox(); l != sandbox.Reduced {
		t.Fatalf("level %v after a full refusal, want reduced", l)
	}
}

func TestNoSandboxFailsClosed(t *testing.T) {
	s := &tabSandboxState
	s.mu.Lock()
	done, level, why := s.done, s.level, s.why
	s.done, s.level, s.why = true, sandbox.None, "test: no sandbox"
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.done, s.level, s.why = done, level, why
		s.mu.Unlock()
	}()
	h := startTabs(t, Config{TabProcesses: true}, false)
	h.on(func() {
		if level, why := tabSandbox(); level != sandbox.None {
			t.Errorf("sandbox level changed: %v %q", level, why)
		}
		tab := h.b.newTab("https://example.test/")
		p, ok := tab.page.(*remotePage)
		if !ok || !p.isCrashed() || p.current() != nil {
			t.Errorf("unavailable sandbox started a web page: %T (failed=%v, process=%v)", tab.page, ok && p.isCrashed(), ok && p.current() != nil)
			return
		}
		p.Reload()
		if p.current() != nil {
			t.Error("reload started a process without a sandbox")
		}
		id := widgetid.ID("abcdefghijklmnopqrstuvwxyz")
		p.Close()
		tab.page = h.b.newBoundTabPage(tab, id)
		widget, ok := tab.page.(*remotePage)
		if !ok || widget.widget != id {
			t.Error("unavailable sandbox lost the widget identity")
			return
		}
		widget.Navigate(id.Origin() + "/")
		if tab.page != widget || !widget.isCrashed() || widget.current() != nil {
			t.Error("failed widget navigation replaced the page or started a process")
		}
		h.b.navigateInput(tab, "about:settings")
		if _, ok := tab.page.(*remotePage); ok {
			t.Error("settings did not open from the failed tab")
		}
	})
}
