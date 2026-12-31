//go:build linux && !android && !nogpu

package tab

import (
	"browser/platform/gpu/gles"
	"browser/platform/gpu/proto"
	"browser/platform/sandbox"
	"browser/webapi"
	"sync"
	"sync/atomic"
)

func prepareGPU(c *sandbox.Child) error {
	webapi.SetTabGPU(nil)
	if c.Caps&sandbox.GPU == 0 {
		return nil
	}
	s, _, err := gles.Init(gles.InitOptions{})
	if err != nil {
		return nil
	}
	if err = s.Warm(); err != nil {
		return nil
	}
	webapi.SetTabGPU(func(v int, f proto.ContextFlag, w, h int, _ string) (proto.Conn, error) {
		c, err := s.OpenLocal(v, f, w, h)
		if err != nil {
			return nil, err
		}
		liveGPU.Add(1)
		return &countedGPU{Conn: c}, nil
	})
	return nil
}

var liveGPU atomic.Int32

func gpuContextCount() int { return int(liveGPU.Load()) }

type countedGPU struct {
	proto.Conn
	once sync.Once
}

func (c *countedGPU) Close() { c.once.Do(func() { c.Conn.Close(); liveGPU.Add(-1) }) }
