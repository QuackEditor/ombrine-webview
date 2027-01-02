package proto

import "browser/tabproc/wire"

// Benchmark evaluation (KBenchEval): the parent sends a script, the tab
// answers "=" and the result's JSON, or "!" and the error. Only for a
// tab started with Init.Bench (cmd/perfbench's tab-mode driver); the
// browser never starts one.

// MaxBenchScript bounds a benchmark script; MaxBenchResult its answer.
const (
	MaxBenchScript = 64 << 10
	MaxBenchResult = wire.MaxMsg - 1024
)
