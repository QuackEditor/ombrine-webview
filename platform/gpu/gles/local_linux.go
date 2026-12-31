//go:build linux && !android && !nogpu

package gles

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"browser/platform/gpu/proto"
)

// LocalConn drives the helper's validated executor inside a sandboxed tab.
// Each context owns bounded staging memory and a dedicated driver thread.
// Native hangs end this tab, never the browser's IPC worker.
type LocalConn struct {
	enc      proto.Encoder
	shm      []byte
	up, down uint32
	jobs     chan localJob
	lost     atomic.Bool
	closed   bool
}
type localJob struct {
	msg  []byte
	done chan localResult
}
type localResult struct {
	reply *proto.Reply
	err   error
}

var localContexts atomic.Int32
var localDriver sync.Mutex
var errLocal = errors.New("gles: local context unavailable")

func (s *Server) OpenLocal(version int, flags proto.ContextFlag, w, h int) (proto.Conn, error) {
	if version < 1 || version > 2 || w < 1 || h < 1 || w > proto.MaxDim || h > proto.MaxDim {
		return nil, errLocal
	}
	if localContexts.Add(1) > 8 {
		localContexts.Add(-1)
		return nil, errLocal
	}
	c := &LocalConn{shm: make([]byte, proto.DefaultUploadSize+proto.DefaultDownloadSize), jobs: make(chan localJob)}
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer localContexts.Add(-1)
		e := newExecutor(s.g, c.shm, proto.DefaultUploadSize, proto.DefaultDownloadSize, s.lim)
		defer func() { localDriver.Lock(); defer localDriver.Unlock(); e.destroyAll() }()
		for job := range c.jobs {
			var result localResult
			e.send = func(b []byte) error {
				r := new(proto.Reply)
				err := proto.ParseReply(b, r)
				result.reply = r
				return err
			}
			localDriver.Lock()
			if e.cur != nil && !e.makeCurrent(e.cur.egl) {
				result.err = errLocal
			} else {
				result.err = e.handle(job.msg)
			}
			// A non-surfaceless EGL display shares its probe pbuffer. Release
			// it between jobs so another context's driver thread can bind it.
			if !e.g.makeCurrent(0) && result.err == nil {
				result.err = errLocal
			}
			e.current = 0
			localDriver.Unlock()
			job.done <- result
		}
	}()
	c.enc.Op(proto.OpCreateContext, 1, uint32(version), uint32(flags), uint32(w), uint32(h))
	if _, err := c.Sync(proto.DefaultFlushDeadline); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func (c *LocalConn) Enc() *proto.Encoder { return &c.enc }
func (c *LocalConn) Upload(n int) (proto.Ref, []byte, error) {
	if n < 0 || n > proto.DefaultUploadSize || c.Lost() {
		return proto.Ref{}, nil, errLocal
	}
	if uint64(c.up)+uint64(n) > proto.DefaultUploadSize {
		if err := c.Flush(); err != nil {
			return proto.Ref{}, nil, err
		}
	}
	r := proto.Ref{Off: c.up, Len: uint32(n)}
	c.up += (uint32(n) + 63) &^ 63
	return r, c.shm[r.Off : r.Off+r.Len], nil
}
func (c *LocalConn) Download(n int) (proto.Ref, error) {
	if n < 0 || uint64(c.down)+uint64(n) > proto.DefaultDownloadSize || c.Lost() {
		return proto.Ref{}, errLocal
	}
	r := proto.Ref{Off: proto.DefaultUploadSize + c.down, Len: uint32(n)}
	c.down += uint32(n)
	return r, nil
}
func (c *LocalConn) run(timeout time.Duration) (*proto.Reply, error) {
	if c.Lost() || c.enc.Len() > proto.MaxMessage {
		return nil, errLocal
	}
	b := c.enc.AppendBytes(nil)
	c.enc.Reset()
	done := make(chan localResult, 1)
	if timeout <= 0 || timeout > proto.DefaultFlushDeadline {
		timeout = proto.DefaultFlushDeadline
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case c.jobs <- localJob{b, done}:
	case <-timer.C:
		os.Exit(3)
	}
	select {
	case r := <-done:
		c.up = 0
		if r.err != nil || r.reply != nil && r.reply.Status != proto.StatusOK {
			c.lost.Store(true)
			return r.reply, errLocal
		}
		return r.reply, nil
	case <-timer.C:
		os.Exit(3)
	}
	return nil, errLocal
}
func (c *LocalConn) Flush() error { _, err := c.run(proto.DefaultFlushDeadline); return err }
func (c *LocalConn) Sync(t time.Duration) (*proto.Reply, error) {
	c.enc.Op(proto.OpReply, 1)
	r, err := c.run(t)
	c.down = 0
	return r, err
}
func (c *LocalConn) Downloaded(r proto.Ref) []byte {
	if uint64(r.Off)+uint64(r.Len) > uint64(len(c.shm)) || r.Off < proto.DefaultUploadSize {
		return nil
	}
	return c.shm[r.Off : r.Off+r.Len]
}
func (c *LocalConn) Lost() bool { return c.lost.Load() }
func (c *LocalConn) LossCause() (string, bool) {
	if c.Lost() {
		return errLocal.Error(), false
	}
	return "", false
}
func (c *LocalConn) SetOnLost(fn func()) {}
func (c *LocalConn) Close() {
	if c.closed {
		return
	}
	c.closed = true
	if !c.lost.Load() {
		c.enc.Op(proto.OpDestroyContext, 1)
		c.Flush()
	}
	close(c.jobs)
	c.lost.Store(true)
}
