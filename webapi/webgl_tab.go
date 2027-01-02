//go:build !quack

package webapi

import "browser/platform/gpu/proto"

// SetTabGPU installs the in-tab renderer before any windows exist.
func SetTabGPU(open func(int, proto.ContextFlag, int, int, string) (proto.Conn, error)) {
	webglGPUAvailable = func() (bool, string) { return open != nil, "tab policy" }
	webglGPUOpen = open
}
