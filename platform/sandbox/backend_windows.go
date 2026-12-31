//go:build windows && !nogpu

package sandbox

import (
	"browser/platform/helper"
)

// reducedMode is the helper mode behind Reduced (no AppContainer: the
// network stays reachable).
const reducedMode = int(helper.ModeLandlockOnly)

func supported(caps Cap) error { return nil }

// policyFor: the token and the job are fixed on Windows; the system font
// directory is readable from an AppContainer.
func policyFor(caps Cap) (*helper.Policy, error) {
	if err := supported(caps); err != nil {
		return nil, err
	}
	return &helper.Policy{}, nil
}

// Hardware media needs D3D desktop access and driver-generated code.
// GPU-only tabs have no Windows backend and keep all strict locks.
func lockSteps(caps Cap) []string {
	if caps&(VideoDecode|VideoEncode) != 0 {
		return []string{helper.LockStrictHandle}
	}
	return []string{helper.LockNoDynCode, helper.LockStrictHandle, helper.LockWin32k}
}

func spawn(o helper.SpawnOptions, caps Cap) (*helper.Process, error) {
	o.Desktop = caps&(VideoDecode|VideoEncode) != 0 // D3D11 needs the desktop
	return helper.Spawn(o)
}

func closeHelper(h *helper.Process) { h.Conn.Close() }

func parentConn(h *helper.Process) MsgConn { return &streamConn{rw: h.Conn} }

func childConn(s *helper.Stage2) (MsgConn, error) { return &streamConn{rw: s.Conn}, nil }
