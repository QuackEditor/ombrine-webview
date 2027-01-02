package host

import (
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"encoding/binary"
	"io"
	"sync"
	"time"
)

type lifecycle struct {
	downloadClosing   bool
	callbacks         sync.WaitGroup
	closeResult       chan bool
	oomAt             time.Time
	pressureAt        time.Time
	visible           bool
	mu                sync.Mutex
	at                time.Time
	pending, stopping bool
	downloads         int
	value             proto.Lifecycle
	closeAsked        time.Time
	navAsked          time.Time
	closePrompt       bool
}

// Lifecycle returns the cached report and starts at most one poll per second.
// A missing reply cannot block the UI or the host's single mux worker.
func (t *Tab) Lifecycle() proto.Lifecycle {
	t.life.mu.Lock()
	v := t.life.value
	if time.Since(t.life.at) > 3*time.Second {
		v = proto.Lifecycle{}
	}
	if !t.life.pending && time.Since(t.life.at) >= time.Second {
		t.life.pending = true
		t.life.at = time.Now()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			m, err := t.mux.Call(ctx, proto.KLifecycle, nil)
			var v proto.Lifecycle
			if err == nil {
				v, err = proto.DecodeLifecycle(m.Payload)
			}
			t.life.mu.Lock()
			t.life.pending = false
			switch {
			case err == nil:
				t.life.value = v
				t.lifeEnforceLocked(v)
			case t.life.value.Pressure:
				// The tab reported pressure and no longer answers. That is
				// not "no pressure": its last report stands, with the OS's
				// figure in place of the weight it no longer reports.
				if bytes, ok := t.ProcessMemory(); ok {
					v := t.life.value
					v.Weight = bytes
					t.lifeEnforceLocked(v)
				}
			}
			// A failed poll keeps the last report otherwise (Lifecycle
			// shows it as none once it is stale).
			t.life.mu.Unlock()
		}()
	}
	t.life.mu.Unlock()
	return v
}

// lifeEnforceLocked acts on a tab's report, the tab's own word for
// whether it is under pressure, the OS's for the weight when the tab
// stopped answering: trim a background tab that reports pressure, and
// stop one that keeps reporting it with real weight.
func (t *Tab) lifeEnforceLocked(v proto.Lifecycle) {
	// Child claims can only stop their own process, never contribute to
	// selection of an in-process governor victim.
	if !v.Pressure {
		t.life.pressureAt = time.Time{}
	} else if t.life.pressureAt.IsZero() {
		t.life.pressureAt = time.Now()
		go t.Trim(true)
	} else if v.Weight >= 64<<20 && time.Since(t.life.oomAt) > 30*time.Second && time.Since(t.life.pressureAt) >= 3*time.Second && (!t.life.visible || v.HardLimit && time.Since(t.life.pressureAt) >= 4*time.Second) {
		t.life.oomAt = time.Now()
		go t.StopOutOfMemory()
	}
}
func (t *Tab) MayPromptOnClose() bool {
	// Broker authority: an activation must have followed the current commit.
	_, ok := t.net.Docs.Top()
	if !ok {
		return false
	}
	return t.unloadActive.Load()
}
func (t *Tab) ConfirmClose(done func(bool)) {
	t.life.mu.Lock()
	if t.life.closeResult != nil {
		t.life.mu.Unlock()
		return
	}
	answer := make(chan bool, 1)
	t.life.closeResult = answer
	t.life.closeAsked = time.Now()
	t.life.closePrompt = false
	t.life.mu.Unlock()
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		defer func() {
			t.life.mu.Lock()
			t.life.closeResult = nil
			t.life.closeAsked = time.Time{}
			t.life.mu.Unlock()
		}()
		ack := make(chan struct{}, 1)
		go func() { t.mux.Call(ctx, proto.KConfirmClose, nil); ack <- struct{}{} }()
		timer := time.NewTimer(1500 * time.Millisecond)
		defer timer.Stop()
		finish := func() {
			t.life.mu.Lock()
			prompted := t.life.closePrompt
			t.life.mu.Unlock()
			if !prompted {
				done(true)
				return
			}
			// Only the browser's real dialog result may veto a close. A child
			// replying false or withholding its acknowledgement has no authority.
			select {
			case ok := <-answer:
				done(ok)
			case <-t.Done():
				done(true)
			}
		}
		select {
		case ok := <-answer:
			done(ok)
		case <-ack:
			finish()
		case <-timer.C:
			finish()
		case <-t.Done():
			done(true)
		}
	}()
}

// StopScript asks the tab to stop its running script (the page lives
// on, as in one process); a tab that does not answer is killed. A tab
// that answers but goes on only spends its own process's time: closing
// the tab ends it.
func (t *Tab) StopScript() { t.stopLifecycle(proto.KStopScript) }

// StopOutOfMemory ends the tab process: the browser does not take the
// tab's word that it released its memory.
func (t *Tab) StopOutOfMemory() { t.Kill() }
func (t *Tab) stopLifecycle(kind wire.Kind) {
	t.life.mu.Lock()
	if t.life.stopping {
		t.life.mu.Unlock()
		return
	}
	t.life.stopping = true
	t.life.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		_, err := t.mux.Call(ctx, kind, nil)
		if err != nil {
			t.Kill()
		}
		t.life.mu.Lock()
		t.life.stopping = false
		t.life.mu.Unlock()
	}()
}

func (t *Tab) DiscardSnapshot(ctx context.Context) (proto.DiscardSnapshot, func(), error) {
	_, body, err := t.mux.CallStream(ctx, proto.KDiscard, nil)
	if err != nil || body == nil {
		if err == nil {
			err = proto.ErrBad
		}
		return proto.DiscardSnapshot{}, func() {}, err
	}
	release := func() { body.Close() }
	var h [4]byte
	if _, err = io.ReadFull(body, h[:]); err != nil {
		release()
		return proto.DiscardSnapshot{}, func() {}, err
	}
	n := binary.LittleEndian.Uint32(h[:])
	if n > 32<<10 {
		release()
		return proto.DiscardSnapshot{}, func() {}, proto.ErrBad
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(body, b); err != nil {
		release()
		return proto.DiscardSnapshot{}, func() {}, err
	}
	v, err := proto.DecodeDiscardSnapshot(b)
	u, _ := t.Committed()
	if err != nil || v.URL != u {
		release()
		return proto.DiscardSnapshot{}, func() {}, proto.ErrBad
	}
	return v, release, nil
}

func (t *Tab) authorizeUnload() {
	t.life.mu.Lock()
	t.life.navAsked = time.Now()
	t.life.closePrompt = false
	t.life.mu.Unlock()
}
