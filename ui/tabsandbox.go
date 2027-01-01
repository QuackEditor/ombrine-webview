package ui

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"browser/internal/androidenv"
	"browser/internal/i18n"
	"browser/platform/sandbox"
	"browser/profile"
)

// Where tab processes run, decided once per session and only lowered:
//
//   - the full sandbox (namespaces, Landlock, seccomp on Linux; the
//     system's on macOS and Windows);
//   - else, on Linux, the reduced one (Landlock and seccomp without
//     namespaces: Ubuntu 23.10 and later refuse user namespaces to
//     programs without an AppArmor profile that allows them, which the
//     .deb installs for /usr/bin/ombrine but a copy elsewhere lacks).
//     Tabs there get no GPU or hardware video (tabproc/host gpumedia.go);
//   - else (no Landlock either, e.g. Raspberry Pi OS; no sandbox on
//     this system at all) tabs run in the browser process, as with tab
//     processes off, and the window says so once (sessionBarNoSandbox).
//
// The static checks (sandbox.Available) can be wrong both ways; a tab
// process the system refuses at start (sandbox.Unavailable: ErrConfine)
// lowers the level for the rest of the session. Tabs already running
// keep their process. Never based on anything a page can influence: the
// refusals happen before a tab process runs any page.
var tabSandboxState struct {
	mu    sync.Mutex
	done  bool
	level sandbox.Level // None: tabs run in the browser process
	why   string        // why not the full sandbox ("" when full)
}

// tabSandbox returns the level tab processes run at (probed on first use)
// and, below the full sandbox, why.
func tabSandbox() (sandbox.Level, string) {
	s := &tabSandboxState
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		s.done = true
		s.level, s.why = probeTabSandbox()
		logTabSandbox(s.level, s.why)
	}
	return s.level, s.why
}

func probeTabSandbox() (sandbox.Level, string) {
	if androidenv.Active() {
		// Apps get neither user namespaces nor Landlock: the
		// seccomp-only sandbox is the one there.
		if err := reducedAvailable(); err != nil {
			return sandbox.None, sandboxWhy(err)
		}
		return sandbox.Reduced, ""
	}
	_, err := sandbox.Available(sandbox.ReadFonts, sandbox.Full)
	if err == nil {
		return sandbox.Full, ""
	}
	return reducedOrNone(err)
}

// reducedAvailable reports whether the reduced sandbox can run (a
// variable for tests).
var reducedAvailable = func() error {
	_, err := sandbox.AvailableExact(sandbox.ReadFonts, sandbox.Reduced)
	return err
}

// reducedOrNone is the level below the full sandbox, given why it is not
// full, and the reason to show.
func reducedOrNone(full error) (sandbox.Level, string) {
	why := sandboxWhy(full)
	err := reducedAvailable()
	if err == nil {
		return sandbox.Reduced, why
	}
	if r := sandboxWhy(err); r != why {
		why += "; " + r
	}
	return sandbox.None, why
}

// sandboxWhy is err's message without the sandbox package's prefixes.
func sandboxWhy(err error) string {
	s := err.Error()
	for _, p := range []string{sandbox.ErrWeak.Error() + ": ", sandbox.ErrUnavailable.Error() + ": "} {
		s = strings.TrimPrefix(s, p)
	}
	return s
}

// tabSandboxRefused records that the system refused a tab process at
// level (err: sandbox.Unavailable) and lowers the session's level.
func tabSandboxRefused(level sandbox.Level, err error) {
	s := &tabSandboxState
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done || s.level != level || s.level == sandbox.None {
		return // already lowered by another tab
	}
	if level == sandbox.Full && !androidenv.Active() {
		s.level, s.why = reducedOrNone(err)
	} else {
		s.level, s.why = sandbox.None, sandboxWhy(err)
	}
	logTabSandbox(s.level, s.why)
}

func logTabSandbox(level sandbox.Level, why string) {
	switch {
	case level == sandbox.None:
		fmt.Fprintf(os.Stderr, "tab processes: no sandbox on this system, tabs run in the browser process: %s\n", why)
	case why != "":
		fmt.Fprintf(os.Stderr, "tab processes: reduced sandbox (no namespaces, no GPU or hardware video in tabs): %s\n", why)
	}
}

// tabSandboxLevel is the sandbox a new tab process requires: exactly
// (host.Options.ExactLevel), as the reduced one is chosen after the
// system refused the full one, which may still look available.
func tabSandboxLevel() sandbox.Level {
	if l, _ := tabSandbox(); l == sandbox.Reduced {
		return sandbox.Reduced
	}
	return sandbox.Full
}

// tabSandboxStatus is the settings page's line about the sandbox tabs get
// here ("" for the full sandbox).
func tabSandboxStatus() string {
	level, why := tabSandbox()
	switch level {
	case sandbox.None:
		return i18n.T("settings.tab_processes.none", "This system does not allow the sandbox, so tabs run in the browser process without it ({why}).", "why", why)
	case sandbox.Reduced:
		if androidenv.Active() {
			return ""
		}
		return i18n.T("settings.tab_processes.reduced", "This system does not allow the full sandbox, so tabs use a reduced one, without the GPU or hardware video ({why}). On Ubuntu, installing Ombrine from its .deb package allows the full sandbox.", "why", why)
	}
	return ""
}

// noteTabInProcess shows, once per window, that a tab that should have
// had a sandboxed process runs in the browser process.
// Another bar in the way: shown when that one closes (hideSessionBar).
func (b *Browser) noteTabInProcess() {
	if b.noSandboxWarned {
		return
	}
	if b.sbar != nil {
		b.noSandboxPending = true
		return
	}
	b.noSandboxWarned, b.noSandboxPending = true, false
	b.showSessionBar(sessionBarNoSandbox, profile.SessionState{}, nil)
}

// noSandboxBarText is the bar's message and button.
func noSandboxBarText() (msg, button string) {
	return i18n.T("tabproc.no_sandbox", "Tabs are not sandboxed on this system: a flaw in a page could reach your saved passwords, cookies, files and other tabs."),
		i18n.T("updates.details", "Details")
}
