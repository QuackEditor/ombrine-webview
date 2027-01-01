package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"browser/tabproc/proto"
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
