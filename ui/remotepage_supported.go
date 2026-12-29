//go:build (linux && !android && !nogpu) || (windows && !nogpu)

package ui

// tabProcessBuild: this build has sandboxed tab processes (tabproc,
// platform/sandbox). Android x86_64 builds as linux with nogpu.
const tabProcessBuild = true
