//go:build !linux

package tab

// gettid: no thread IDs for the benchmark outside Linux (bench.go).
func gettid() int { return 0 }
