//go:build !windows

package tabproc

// DefaultShm is the frame memory of a tab process: shared memory costs
// nothing until written, and this holds two frames of a large window.
const DefaultShm = 256 << 20
