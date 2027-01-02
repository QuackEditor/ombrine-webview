package host

import (
	"os"
	"sync"
	"time"

	"browser/platform/sandbox"
	"browser/tabproc"
)

// A spare tab process hides the 0.3 to 0.7 s a tab process takes to
// start (exec, sandbox setup, the Go runtime and the engine's package
// initialisation): the browser keeps one strict process started ahead,
// and Start adopts it when the new tab needs exactly that process.
//
// A spare has never seen a page, a URL or a profile: it is a fresh
// process, so handing it to any site shares nothing between sites. It
// is only ever the strict process (no GPU or hardware video
// capabilities, the default frame memory) at the level the browser
// chose (EnableSpare); a tab that needs anything else starts its own.

// spareDelay is how long after a spare is taken the next one starts, so
// it does not compete with the new tab's first load.
const spareDelay = 2 * time.Second

var spare struct {
	mu      sync.Mutex
	on      bool
	req     sandbox.Level
	exact   bool
	gen     uint64 // bumped by every Enable/Disable: a start of an older generation is dropped
	p       *tabproc.Proc
	stderr  *os.File // the spare's stderr pipe (its writer), closed when adopted or dropped
	pending bool     // a start is scheduled or running
}

// EnableSpare keeps one spare tab process at level req (exact as
// Options.ExactLevel). A different level drops the current spare.
func EnableSpare(req sandbox.Level, exact bool) {
	spare.mu.Lock()
	if spare.on && spare.req == req && spare.exact == exact {
		spare.mu.Unlock()
		return
	}
	old, oldErr := dropSpareLocked()
	spare.on, spare.req, spare.exact = true, req, exact
	spare.gen++
	spare.pending = true
	gen := spare.gen
	spare.mu.Unlock()
	closeSpare(old, oldErr)
	go startSpare(gen, 0)
}

// DisableSpare drops the spare and starts no other (tab processes off,
// the sandbox level changing, memory pressure, shutdown).
func DisableSpare() {
	spare.mu.Lock()
	old, oldErr := dropSpareLocked()
	spare.on = false
	spare.gen++
	spare.pending = false
	spare.mu.Unlock()
	closeSpare(old, oldErr)
}

// SpareRunning reports whether a spare process is ready (tests, about:).
func SpareRunning() bool {
	spare.mu.Lock()
	defer spare.mu.Unlock()
	return spare.p != nil
}

func dropSpareLocked() (*tabproc.Proc, *os.File) {
	p, w := spare.p, spare.stderr
	spare.p, spare.stderr = nil, nil
	return p, w
}

func closeSpare(p *tabproc.Proc, w *os.File) {
	if p != nil {
		p.Kill()
		p.Close()
	}
	if w != nil {
		w.Close()
	}
}

// startSpare starts the spare of generation gen after delay, unless the
// generation changed meanwhile.
func startSpare(gen uint64, delay time.Duration) {
	if delay > 0 {
		time.Sleep(delay)
	}
	spare.mu.Lock()
	if spare.gen != gen || !spare.on || spare.p != nil {
		if spare.gen == gen {
			spare.pending = false
		}
		spare.mu.Unlock()
		return
	}
	req, exact := spare.req, spare.exact
	spare.mu.Unlock()
	w, err := stderrPipe()
	if err != nil {
		spareFailed(gen)
		return
	}
	p, err := tabproc.Spawn(tabproc.SpawnOptions{ShmSize: tabproc.DefaultShm, Require: req, Exact: exact, Stderr: w})
	if err != nil {
		w.Close()
		// The level was refused or the system is short of something:
		// the next tab's own start reports it (the browser lowers the
		// level there); no retry here.
		spareFailed(gen)
		return
	}
	spare.mu.Lock()
	if spare.gen != gen || !spare.on || spare.p != nil {
		spare.mu.Unlock()
		closeSpare(p, w)
		return
	}
	spare.p, spare.stderr, spare.pending = p, w, false
	spare.mu.Unlock()
	go watchSpare(p)
}

func spareFailed(gen uint64) {
	spare.mu.Lock()
	if spare.gen == gen {
		spare.pending = false
	}
	spare.mu.Unlock()
}

// watchSpare forgets a spare that exited before use (killed by the
// system, out of memory) and schedules another.
func watchSpare(p *tabproc.Proc) {
	<-p.Done()
	spare.mu.Lock()
	if spare.p != p {
		spare.mu.Unlock()
		return
	}
	w := spare.stderr
	spare.p, spare.stderr = nil, nil
	gen := spare.gen
	again := spare.on && !spare.pending
	if again {
		spare.pending = true
	}
	spare.mu.Unlock()
	p.Close()
	if w != nil {
		w.Close()
	}
	if again {
		go startSpare(gen, spareDelay)
	}
}

// takeSpare returns the spare if it is the process a tab with these
// options would start, and schedules the next one. The caller owns the
// process; its stderr pipe writer is closed here (the child has its
// copy).
func takeSpare(req sandbox.Level, exact bool, caps sandbox.Cap, shm int64, o *Options) *tabproc.Proc {
	if o.Stderr != nil || o.Test != nil || o.TestSeccompOnly || caps != 0 || shm != tabproc.DefaultShm {
		return nil
	}
	spare.mu.Lock()
	p := spare.p
	if p == nil || !spare.on || spare.req != req || spare.exact != exact {
		spare.mu.Unlock()
		return nil
	}
	select {
	case <-p.Done():
		spare.mu.Unlock()
		return nil // watchSpare replaces it
	default:
	}
	w := spare.stderr
	spare.p, spare.stderr = nil, nil
	gen := spare.gen
	again := !spare.pending
	if again {
		spare.pending = true
	}
	spare.mu.Unlock()
	if w != nil {
		w.Close()
	}
	if again {
		go startSpare(gen, spareDelay)
	}
	return p
}
