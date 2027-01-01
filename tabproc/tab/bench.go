package tab

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// Benchmark evaluation (proto.KBenchEval) for cmd/perfbench's tab-mode
// driver: only in a tab whose Init set Bench, which the browser never
// does. The browser is the caller, so this gives it nothing it lacks;
// the tab's answer is page data, read only by the benchmark.
//
// As perfbench's in-process driver (internal/perfbench ours.go): the
// script's awaited result comes back through console.log, tagged with
// a random token, using the pristine helpers the replay server's script
// saved (window.__pb).

// benchEvalLimit bounds one evaluation; a page stuck in a long task
// answers with an error.
const benchEvalLimit = 60 * time.Second

type benchEval struct {
	loopTID atomic.Int32 // the page loop's thread, once it runs (LoopStart)
	token   string
	busy    chan struct{} // one evaluation at a time

	mu      sync.Mutex
	seq     int
	waiters map[string]chan string
}

func newBenchEval() *benchEval {
	var b [8]byte
	rand.Read(b[:])
	return &benchEval{token: "\x01pbt-" + hex.EncodeToString(b[:]) + ":", busy: make(chan struct{}, 1), waiters: map[string]chan string{}}
}

// console is the page's engine.Config.OnConsole in a benchmark tab.
func (b *benchEval) console(_, msg string) {
	rest, ok := strings.CutPrefix(msg, b.token)
	if !ok {
		return
	}
	id, payload, _ := strings.Cut(rest, ":")
	b.mu.Lock()
	ch := b.waiters[id]
	delete(b.waiters, id)
	b.mu.Unlock()
	if ch != nil {
		ch <- payload
	}
}

func jsString(s string) string {
	q, _ := json.Marshal(s)
	return string(q)
}

// eval runs expr in p and returns "=" and its JSON, or "!" and an error.
func (b *benchEval) eval(p *engine.Page, expr string, cancel <-chan struct{}) string {
	b.mu.Lock()
	b.seq++
	id := strconv.Itoa(b.seq)
	ch := make(chan string, 1)
	b.waiters[id] = ch
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.waiters, id)
		b.mu.Unlock()
	}()
	tag := jsString(b.token + id + ":")
	src := `(function(){var K=window.__pb||{J:JSON.stringify,log:function(m){console.log(m)},P:Promise};` +
		`function out(s){K.log(` + tag + `+s.split('%').join('\\u0025'))}` +
		`try{K.P.resolve((0,eval)(` + jsString("("+expr+"\n)") + `)).then(function(v){var s;try{s=K.J(v===undefined?null:v)}catch(e){s='null'}out('='+(s===undefined?'null':s))},` +
		`function(e){out('!'+String(e&&e.message!==undefined?e.message:e))})}catch(e){out('!'+String(e&&e.message!==undefined?e.message:e))}})()`
	go p.Eval(src) // may block while the page runs a long task
	timer := time.NewTimer(benchEvalLimit)
	defer timer.Stop()
	select {
	case s := <-ch:
		return s
	case <-cancel:
		return "!canceled"
	case <-timer.C:
		return "!evaluation timed out"
	}
}

// benchMessage answers KBenchEval.
func (t *tab) benchMessage(m wire.Msg, r wire.Responder) {
	t.mu.Lock()
	b, p := t.bench, t.page
	t.mu.Unlock()
	if b == nil || p == nil {
		r.Error("not a benchmark tab")
		return
	}
	if len(m.Payload) == 0 || len(m.Payload) > proto.MaxBenchScript {
		r.Error("bad script")
		return
	}
	select {
	case b.busy <- struct{}{}:
	default:
		r.Error("busy")
		return
	}
	expr := string(m.Payload)
	go func() {
		defer func() { <-b.busy }()
		s := b.eval(p, expr, r.Canceled())
		if len(s) > proto.MaxBenchResult {
			s = "!result too large"
		}
		r.Reply(proto.KBenchEval, []byte(s))
	}()
}

// benchTracer is a benchmark tab's engine.Config.Tracer: it keeps the page
// loop on one thread and records it, so the benchmark reads that thread's
// CPU time as perfbench's in-process driver does (its "main CPU").
type benchTracer struct{ b *benchEval }

func (t benchTracer) LoopStart() {
	runtime.LockOSThread()
	t.b.loopTID.Store(int32(gettid()))
}
func (benchTracer) Begin(string) {}
func (benchTracer) End(string)   {}

// benchLoopMessage answers KBenchLoop: the loop thread's ID (0 before it runs).
func (t *tab) benchLoopMessage(r wire.Responder) {
	t.mu.Lock()
	b := t.bench
	t.mu.Unlock()
	if b == nil {
		r.Error("not a benchmark tab")
		return
	}
	var w wire.Writer
	w.U32(uint32(b.loopTID.Load()))
	r.Reply(proto.KBenchLoop, w.Out())
}
