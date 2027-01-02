//go:build quack

package js

// There is no debugger or sampling profiler in the extension host.
// Keep ordinary exception stacks, interrupt checks and source positions.
const debuggerEnabled = false
