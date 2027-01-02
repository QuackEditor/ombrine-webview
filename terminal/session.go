package terminal

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config configures a PTY-backed terminal session. Zero values use the
// user's shell, environment and home directory.
type Config struct {
	Shell string
	Args  []string
	Env   []string
	Dir   string

	// OnOutput runs after the session consumes output or whenever the
	// screen may have changed (it is called from the reader goroutine).
	OnOutput func()
	// OnTitle runs when the child sets the window title (OSC 0/2).
	OnTitle func(string)
	OnExit  func(error)
}

// Session is a child process running on a pseudo-terminal, connected to
// an Emulator. Its output can be fed concurrently with Input and Resize.
type Session struct {
	emu *Emulator
	cfg Config
	pty *ptyProcess

	closing   atomic.Bool
	closeOnce sync.Once
	done      chan struct{}

	titleMu   sync.Mutex
	lastTitle string
}

// Start launches cfg.Shell (or the user's shell) on a new pseudo-terminal
// and starts reading its output into emu.
func Start(emu *Emulator, cfg Config) (*Session, error) {
	if emu == nil {
		return nil, errors.New("terminal: nil emulator")
	}
	if cfg.Shell == "" {
		cfg.Shell, cfg.Args = defaultShell()
	}
	if cfg.Env == nil {
		cfg.Env = defaultEnv()
	}
	if cfg.Dir == "" {
		cfg.Dir = defaultDir()
	}
	cols, rows := emu.Size()
	p, err := startPTY(cfg.Shell, cfg.Args, cfg.Env, cfg.Dir, cols, rows)
	if err != nil {
		return nil, err
	}
	s := &Session{emu: emu, cfg: cfg, pty: p, done: make(chan struct{})}
	go s.readLoop()
	return s, nil
}

// Emulator returns the session's screen emulator.
func (s *Session) Emulator() *Emulator { return s.emu }

// Done is closed when the child process has exited and the reader has
// finished.
func (s *Session) Done() <-chan struct{} { return s.done }

// Write sends input bytes to the child.
func (s *Session) Write(p []byte) (int, error) {
	if s == nil || s.pty == nil || s.closing.Load() {
		return 0, errors.New("terminal: session closed")
	}
	return s.pty.write(p)
}

// Resize resizes the screen and tells the kernel the new character grid
// size (the child receives SIGWINCH).
func (s *Session) Resize(cols, rows int) error {
	if s == nil || s.emu == nil {
		return errors.New("terminal: nil session")
	}
	s.emu.Resize(cols, rows)
	if s.pty == nil {
		return nil
	}
	return s.pty.resize(cols, rows)
}

// Close hangs up the pseudo-terminal, terminates the child's process
// group and waits briefly for it to exit. It is idempotent.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() {
		s.closing.Store(true)
		if s.pty != nil {
			err = s.pty.close()
		}
		select {
		case <-s.done:
		case <-time.After(closeWait):
		}
	})
	return err
}

func (s *Session) readLoop() {
	defer close(s.done)
	buf := make([]byte, 32<<10)
	for {
		n, err := s.pty.read(buf)
		if n > 0 {
			if reply := s.emu.Feed(buf[:n]); len(reply) > 0 {
				_, _ = s.pty.write(reply)
			}
			s.checkTitle()
			if s.cfg.OnOutput != nil {
				s.cfg.OnOutput()
			}
		}
		if err != nil {
			break
		}
	}
	// The PTY is gone or closed: wait for the child to be reaped.
	<-s.pty.waitCh
	exitErr := s.pty.exitError()
	if !s.closing.Load() {
		msg := "\r\n[process exited"
		if exitErr != nil {
			msg += ": " + exitErr.Error()
		}
		msg += "]\r\n"
		_ = s.emu.Feed([]byte(msg))
		s.checkTitle()
		if s.cfg.OnOutput != nil {
			s.cfg.OnOutput()
		}
	}
	if s.cfg.OnExit != nil {
		s.cfg.OnExit(exitErr)
	}
}

func (s *Session) checkTitle() {
	title := s.emu.Title()
	s.titleMu.Lock()
	changed := title != s.lastTitle
	s.lastTitle = title
	s.titleMu.Unlock()
	if changed && s.cfg.OnTitle != nil {
		s.cfg.OnTitle(title)
	}
}

func defaultShell() (string, []string) {
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		return shell, nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" || !strings.HasPrefix(shell, "/") {
		shell = "/bin/sh"
	}
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	return shell, nil
}

func defaultEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+4)
	hasLang := false
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "TERM="),
			strings.HasPrefix(kv, "COLORTERM="),
			strings.HasPrefix(kv, "TERM_PROGRAM="),
			strings.HasPrefix(kv, "TERM_PROGRAM_VERSION="):
			continue
		case strings.HasPrefix(kv, "LANG="), strings.HasPrefix(kv, "LC_ALL="), strings.HasPrefix(kv, "LC_CTYPE="):
			hasLang = true
		}
		out = append(out, kv)
	}
	out = append(out,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=Ombrine",
	)
	if !hasLang {
		out = append(out, "LANG=C.UTF-8")
	}
	return out
}

func defaultDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}
