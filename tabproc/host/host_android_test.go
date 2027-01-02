package host

import "browser/platform/sandbox"

// On Android tabs run with the Reduced sandbox (seccomp only, as
// ui.tabSandboxLevel): the tests use it too, instead of skipping for want
// of Full.
func init() { testRequire = sandbox.Reduced }
