//go:build !((linux && !android && !nogpu) || (windows && !nogpu))

package ui

// tabProcessBuild: no sandboxed tab processes in this build; the
// -tab-process flag is ignored, as on macOS.
const tabProcessBuild = false
