//go:build (!linux && !darwin && !windows) || ios

package terminal

import (
	"errors"
	"time"
)

const closeWait = 600 * time.Millisecond

var errUnsupported = errors.New("terminal: pseudo-terminals are only implemented on Linux, macOS and Windows in this experiment")

type ptyProcess struct {
	waitCh chan struct{}
	closed bool
}

func startPTY(shell string, args, env []string, dir string, cols, rows int) (*ptyProcess, error) {
	return nil, errUnsupported
}

func (p *ptyProcess) read(b []byte) (int, error)  { return 0, errors.New("terminal: closed") }
func (p *ptyProcess) write(b []byte) (int, error) { return 0, errors.New("terminal: closed") }
func (p *ptyProcess) resize(cols, rows int) error { return errors.New("terminal: closed") }
func (p *ptyProcess) exitError() error            { return errUnsupported }
func (p *ptyProcess) close() error                { return nil }
