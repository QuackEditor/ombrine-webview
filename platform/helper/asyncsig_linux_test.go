//go:build linux

package helper

import (
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// TestNoAsyncSignalToParent: a locked-down helper cannot make the kernel
// signal its parent through its socket (F_SETOWN to the parent,
// F_SETSIG, O_ASYNC: the next message from the parent would deliver the
// signal, SIGKILL included, past the kill rules). Found by a security
// review of ModeSeccompOnly, where the helper runs as the browser's
// user; the filter refuses it in every mode.
func TestNoAsyncSignalToParent(t *testing.T) {
	if target := os.Getenv("HELPER_ASYNCSIG_PARENT"); target != "" {
		parent, _ := strconv.Atoi(target)
		if err := installSeccomp(SeccompOptions{PID: os.Getpid(), NoFiles: true}); err != nil {
			os.Exit(10)
		}
		code := byte(0)
		for i, op := range [][2]uintptr{
			{syscall.F_SETOWN, uintptr(parent)},
			{syscall.F_SETSIG, uintptr(syscall.SIGUSR1)},
		} {
			if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, 3, op[0], op[1]); e != syscall.EPERM {
				code |= 1 << i
			}
		}
		// a null argument: unfiltered, the kernel answers EFAULT
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, 3, 0x8901, 0); e != syscall.EPERM {
			code |= 4 // FIOSETOWN
		}
		// O_ASYNC itself stays allowed: without an owner it signals no one.
		if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, 3, syscall.F_SETFL, syscall.O_NONBLOCK|syscall.O_ASYNC); e != 0 {
			code |= 8
		}
		syscall.Write(3, []byte{code})
		var b [1]byte
		syscall.Read(3, b[:]) // the parent's message: no signal may follow
		time.Sleep(300 * time.Millisecond)
		os.Exit(0)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR1)
	defer signal.Stop(ch)
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	a, b := os.NewFile(uintptr(pair[0]), "parent"), os.NewFile(uintptr(pair[1]), "child")
	defer a.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := os.StartProcess(exe, []string{exe, "-test.run=^TestNoAsyncSignalToParent$"}, &os.ProcAttr{
		Env:   append(os.Environ(), "HELPER_ASYNCSIG_PARENT="+strconv.Itoa(os.Getpid())),
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr, b},
	})
	b.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { p.Kill(); p.Wait() }()
	syscall.SetsockoptTimeval(pair[0], syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 10})
	var code [1]byte
	if n, err := a.Read(code[:]); err != nil || n != 1 {
		t.Fatalf("child report: %v", err)
	}
	if code[0] != 0 {
		t.Fatalf("child: owner calls not refused (bits %#x: 1 F_SETOWN, 2 F_SETSIG, 4 FIOSETOWN, 8 F_SETFL failed)", code[0])
	}
	if _, err := a.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-ch:
		t.Fatalf("the locked-down child signaled its parent: %v", s)
	case <-time.After(time.Second):
	}
}
