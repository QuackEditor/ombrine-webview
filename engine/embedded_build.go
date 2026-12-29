//go:build quack

package engine

// Single-document renderer. Compile out browser registrations and entry
// points so their handlers and data are unreachable to the linker.
const embeddedBuild = true
