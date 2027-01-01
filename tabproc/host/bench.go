package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// BenchEval evaluates a JavaScript expression in a benchmark tab
// (Options.Bench: cmd/perfbench's tab-mode driver) and returns its
// awaited value's JSON. The answer is the tab's word: page data for the
// benchmark, never browser state.
func (t *Tab) BenchEval(ctx context.Context, expr string) (json.RawMessage, error) {
	if !t.o.Bench {
		return nil, errors.New("host: not a benchmark tab")
	}
	if len(expr) == 0 || len(expr) > proto.MaxBenchScript-64 {
		return nil, errors.New("host: bad benchmark script")
	}
	m, err := t.mux.Call(ctx, proto.KBenchEval, []byte(expr))
	if err != nil {
		return nil, err
	}
	s := string(m.Payload)
	if rest, ok := strings.CutPrefix(s, "!"); ok {
		return nil, fmt.Errorf("evaluation threw: %s", rest)
	}
	rest, ok := strings.CutPrefix(s, "=")
	if !ok || !json.Valid([]byte(rest)) {
		return nil, errors.New("host: malformed benchmark answer")
	}
	return json.RawMessage(rest), nil
}

// BenchLoopThread returns the benchmark tab's page-loop thread ID in the
// tab's own PID namespace (0 until the loop runs). The tab's word: the
// benchmark maps it to a host thread of this tab's process only.
func (t *Tab) BenchLoopThread(ctx context.Context) (int, error) {
	if !t.o.Bench {
		return 0, errors.New("host: not a benchmark tab")
	}
	m, err := t.mux.Call(ctx, proto.KBenchLoop, nil)
	if err != nil {
		return 0, err
	}
	r := wire.NewReader(m.Payload)
	tid := r.U32()
	if r.Done() != nil || tid > 1<<22 {
		return 0, errors.New("host: malformed benchmark answer")
	}
	return int(tid), nil
}
