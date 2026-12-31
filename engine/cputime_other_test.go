//go:build !unix && !js && !windows

package engine

import "time"

// cpuTime: no getrusage outside Unix (plan9, wasip1; Windows has
// cputime_windows_test.go); benchmarks report 0 cpu-ns/op.
func cpuTime() time.Duration { return 0 }
