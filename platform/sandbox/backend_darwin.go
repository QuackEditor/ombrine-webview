//go:build darwin && !ios && !nogpu

package sandbox

import (
	"browser/platform/helper"
)

// reducedMode: macOS has one mode (the Seatbelt profile).
const reducedMode = -1

func supported(caps Cap) error { return nil }

// policyFor: the Seatbelt profile allows reading the policy's ReadOnly
// paths and nothing else beyond helper.BaseProfile.
func policyFor(caps Cap) (*helper.Policy, error) {
	if err := supported(caps); err != nil {
		return nil, err
	}
	p := &helper.Policy{Env: []string{"TZ=UTC", "LANG=C.UTF-8"}}
	if caps&ReadFonts != 0 {
		dirs := fontDirs() // globs expanded here, where AssetsV2 can be listed
		p.ReadOnly = append(p.ReadOnly, dirs...)
		p.Env = append(p.Env, fontDirsEnv(dirs))
	}
	return p, nil
}

func lockSteps(caps Cap) []string {
	var rules []string
	if caps&(VideoDecode|VideoEncode) != 0 {
		rules = append(rules, `(allow mach-lookup (xpc-service-name "com.apple.coremedia.videodecoder") (xpc-service-name "com.apple.coremedia.videoencoder"))`)
	}
	if caps&GPU != 0 {
		rules = append(rules, `(allow mach-lookup (global-name "com.apple.MTLCompilerService"))`, `(allow iokit-open (iokit-user-client-class "AGXDeviceUserClient") (iokit-user-client-class "IOAccelerator"))`)
	}
	return rules
}

func spawn(o helper.SpawnOptions, caps Cap) (*helper.Process, error) { return helper.Spawn(o) }

func closeHelper(h *helper.Process) { h.Conn.Close() }

func parentConn(h *helper.Process) MsgConn { return &streamConn{rw: h.Conn} }

func childConn(s *helper.Stage2) (MsgConn, error) { return &streamConn{rw: s.Conn}, nil }
