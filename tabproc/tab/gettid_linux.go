package tab

import "syscall"

// gettid is the calling thread's ID (bench.go).
func gettid() int { return syscall.Gettid() }
