//go:build linux && !android && !nogpu

package gles

import (
	"browser/platform/gpu/proto"
	"testing"
)

func TestLocalConnBounds(t *testing.T) {
	c := &LocalConn{shm: make([]byte, 16)}
	for _, n := range []int{-1, proto.DefaultUploadSize + 1} {
		if _, _, err := c.Upload(n); err == nil {
			t.Fatal("unbounded upload")
		}
	}
	for _, n := range []int{-1, proto.DefaultDownloadSize + 1} {
		if _, err := c.Download(n); err == nil {
			t.Fatal("unbounded download")
		}
	}
	for _, r := range []proto.Ref{{Off: 0, Len: 1}, {Off: ^uint32(0), Len: 2}} {
		if c.Downloaded(r) != nil {
			t.Fatal("invalid readback")
		}
	}
	var server *Server
	if _, err := server.OpenLocal(3, 0, 1, 1); err == nil {
		t.Fatal("invalid version")
	}
	saved := localContexts.Load()
	localContexts.Store(8)
	defer localContexts.Store(saved)
	if _, err := server.OpenLocal(2, 0, 1, 1); err == nil {
		t.Fatal("context budget bypassed")
	}
}
