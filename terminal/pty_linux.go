//go:build linux

package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const closeWait = 600 * time.Millisecond

type winsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

type ptyProcess struct {
	master *os.File
	cmd    *exec.Cmd
	pid    int

	mu      sync.Mutex
	waitCh  chan struct{}
	exitErr error
	exited  bool
	closed  bool
}

func ioctl(fd, req uintptr, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

// startPTY allocates a pseudo-terminal and starts shell with it as its
// controlling terminal, stdin, stdout and stderr.
func startPTY(shell string, args, env []string, dir string, cols, rows int) (*ptyProcess, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("terminal: open /dev/ptmx: %w", err)
	}
	cleanup := func() { _ = master.Close() }
	var unlock int32
	if err := ioctl(master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); err != nil {
		cleanup()
		return nil, fmt.Errorf("terminal: unlock pty: %w", err)
	}
	var ptn uint32
	if err := ioctl(master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&ptn))); err != nil {
		cleanup()
		return nil, fmt.Errorf("terminal: pty number: %w", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", ptn), os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("terminal: open slave pty: %w", err)
	}
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	ws := winsize{Row: uint16(rows), Col: uint16(cols)}
	_ = ioctl(master.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))

	cmd := exec.Command(shell, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.Env = env
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		cleanup()
		return nil, fmt.Errorf("terminal: start %s: %w", shell, err)
	}
	_ = slave.Close()
	p := &ptyProcess{
		master: master,
		cmd:    cmd,
		pid:    cmd.Process.Pid,
		waitCh: make(chan struct{}),
	}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.exitErr = err
		p.exited = true
		p.mu.Unlock()
		close(p.waitCh)
	}()
	return p, nil
}

func (p *ptyProcess) read(b []byte) (int, error) {
	if p.master == nil {
		return 0, errors.New("terminal: closed")
	}
	return p.master.Read(b)
}

func (p *ptyProcess) write(b []byte) (int, error) {
	if p.master == nil {
		return 0, errors.New("terminal: closed")
	}
	return p.master.Write(b)
}

func (p *ptyProcess) resize(cols, rows int) error {
	if p.master == nil {
		return errors.New("terminal: closed")
	}
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols > 65535 {
		cols = 65535
	}
	if rows > 65535 {
		rows = 65535
	}
	ws := winsize{Row: uint16(rows), Col: uint16(cols)}
	return ioctl(p.master.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
}

func (p *ptyProcess) exitError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitErr
}

func (p *ptyProcess) signalGroup(sig syscall.Signal) {
	p.mu.Lock()
	if p.exited {
		p.mu.Unlock()
		return
	}
	pid := p.pid
	p.mu.Unlock()
	_ = syscall.Kill(-pid, sig)
}

func (p *ptyProcess) close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	// Closing the master hangs up the terminal (the kernel sends SIGHUP
	// to its foreground process group). Also signal the shell's own group
	// in case a foreground job ignores it.
	if p.master != nil {
		_ = p.master.Close()
	}
	p.signalGroup(syscall.SIGHUP)
	select {
	case <-p.waitCh:
		return nil
	case <-time.After(closeWait / 2):
	}
	p.signalGroup(syscall.SIGKILL)
	select {
	case <-p.waitCh:
	case <-time.After(closeWait / 2):
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	}
	return nil
}
