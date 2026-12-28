package engine

import (
	"strings"
	"sync"
	"testing"

	"browser/platform"
)

const plPage = `<!doctype html><body style="margin:0">
<button id=b style="width:200px;height:60px" onclick="t.requestPointerLock().then(() => console.log('resolved'), e => console.log('rejected:' + e.name))">lock</button>
<div id=t style="width:300px;height:200px"></div>
<script>
document.addEventListener('pointerlockchange', () => console.log('change:' + (document.pointerLockElement ? document.pointerLockElement.id : 'null')));
document.addEventListener('pointerlockerror', () => console.log('error'));
t.addEventListener('mousemove', e => console.log('move:' + e.movementX + ',' + e.movementY + ',' + e.clientX + ',' + e.clientY));
t.addEventListener('click', () => console.log('click'));
</script>`

type plRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *plRecorder) config(c *Config) {
	c.OnPointerLock = func(on bool, origin string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if on {
			r.calls = append(r.calls, "lock "+origin)
		} else {
			r.calls = append(r.calls, "unlock "+origin)
		}
	}
}

func (r *plRecorder) get() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func plWaitLog(t *testing.T, tp *testPage, want string) {
	t.Helper()
	tp.waitFor(want, func(*Doc) bool {
		for _, l := range tp.logs.get("log ") {
			if l == want {
				return true
			}
		}
		return false
	})
}

// A click locks the pointer: the browser is asked to grab it, mouse input
// goes to the locked element with movementX/Y from the relative motion and
// the coordinates of the lock; the browser ending the lock fires
// pointerlockchange without asking it again.
func TestPointerLockLifecycle(t *testing.T) {
	t.Parallel()
	rec := &plRecorder{}
	s := newServer(t, map[string]string{"/p": plPage})
	tp := newWebPage(t, rec.config)
	tp.load(s.URL + "/p")
	bx, by := tp.center("b")
	tp.clickAt(bx, by)
	plWaitLog(t, tp, "change:t")
	plWaitLog(t, tp, "resolved")
	if c := rec.get(); len(c) != 1 || c[0] != "lock "+s.URL {
		t.Fatalf("OnPointerLock calls %v, want one lock from %s", c, s.URL)
	}
	// the pointer is far away, the motion is relative
	tp.SendInput(platform.MouseEvent{X: 700, Y: 500, Kind: platform.MouseMove, DX: 10, DY: -4})
	plWaitLog(t, tp, "move:10,-4,"+itoa(bx)+","+itoa(by))
	// a click anywhere clicks the locked element
	tp.SendInput(platform.MouseEvent{X: 700, Y: 500, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: 1})
	tp.SendInput(platform.MouseEvent{X: 700, Y: 500, Kind: platform.MouseUp, Button: platform.ButtonLeft})
	plWaitLog(t, tp, "click")
	// Escape in the browser
	tp.SetPointerLockState(false)
	plWaitLog(t, tp, "change:null")
	if c := rec.get(); len(c) != 1 {
		t.Errorf("the browser's own unlock was reported back to it: %v", c)
	}
	// unlocked again: moves hit-test as usual and carry their own motion
	tp.moveSync(100, 100, 0)
	tp.moveSync(110, 95, 0)
	plWaitLog(t, tp, "move:10,-5,110,95")
}

// Without a user gesture requestPointerLock fails: pointerlockerror and a
// rejected promise, and the browser is not asked.
func TestPointerLockNeedsGesture(t *testing.T) {
	t.Parallel()
	rec := &plRecorder{}
	s := newServer(t, map[string]string{"/p": plPage + `<script>setTimeout(() => b.onclick(), 10)</script>`})
	tp := newWebPage(t, rec.config)
	tp.load(s.URL + "/p")
	plWaitLog(t, tp, "rejected:NotAllowedError")
	plWaitLog(t, tp, "error")
	if c := rec.get(); len(c) != 0 {
		t.Errorf("OnPointerLock called without a gesture: %v", c)
	}
}

// document.exitPointerLock, removing the locked element and hiding the
// page each end the lock and ask the browser to release the pointer.
func TestPointerLockExitAndRemoval(t *testing.T) {
	t.Parallel()
	rec := &plRecorder{}
	s := newServer(t, map[string]string{"/p": plPage})
	tp := newWebPage(t, rec.config)
	tp.load(s.URL + "/p")
	bx, by := tp.center("b")
	tp.clickAt(bx, by)
	plWaitLog(t, tp, "change:t")
	tp.Eval("document.exitPointerLock()")
	plWaitLog(t, tp, "change:null")
	tp.clickAt(bx, by)
	tp.waitFor("relock", func(*Doc) bool { return len(rec.get()) == 3 })
	tp.Eval("t.remove()")
	tp.waitFor("unlock on removal", func(*Doc) bool { return len(rec.get()) == 4 })
	tp.Eval("var d = document.createElement('div'); d.id = 't'; document.body.appendChild(d)")
	tp.do(func(*Doc) {}) // the eval task runs before the click
	tp.clickAt(bx, by)
	tp.waitFor("relock", func(*Doc) bool { return len(rec.get()) == 5 })
	tp.SetVisible(false)
	tp.waitFor("unlock when hidden", func(*Doc) bool { return len(rec.get()) == 6 })
	l := "lock " + s.URL
	u := "unlock " + s.URL
	want := []string{l, u, l, u, l, u}
	if c := rec.get(); strings.Join(c, "|") != strings.Join(want, "|") {
		t.Errorf("OnPointerLock calls %v, want %v", c, want)
	}
}

// allow-pointer-lock is a sandbox flag that nested frames only keep when
// every level grants it.
func TestSandboxPointerLockFlag(t *testing.T) {
	f := parseSandboxTokens("allow-scripts allow-pointer-lock")
	if !f.pointerLock || !strings.Contains(f.tokens(), "allow-pointer-lock") {
		t.Errorf("flags %+v, tokens %q", f, f.tokens())
	}
	if inheritSandbox(f, parseSandboxTokens("allow-scripts")).pointerLock {
		t.Error("a nested frame without the token kept allow-pointer-lock")
	}
	if !inheritSandbox(f, f).pointerLock {
		t.Error("allow-pointer-lock lost when both levels grant it")
	}
}

// TestPointerLockCoalescedMotion: moves coalesced while the page is busy
// keep the sum of their relative motion.
func TestPointerLockCoalescedMotion(t *testing.T) {
	t.Parallel()
	rec := &plRecorder{}
	s := newServer(t, map[string]string{"/p": plPage})
	tp := newWebPage(t, rec.config)
	tp.load(s.URL + "/p")
	bx, by := tp.center("b")
	tp.clickAt(bx, by)
	plWaitLog(t, tp, "change:t")
	tp.do(func(*Doc) { // the loop is busy: the moves are coalesced into one task
		for i := 0; i < 5; i++ {
			tp.SendInput(platform.MouseEvent{X: 700, Y: 500, Kind: platform.MouseMove, DX: 3, DY: -2})
		}
	})
	plWaitLog(t, tp, "move:15,-10,"+itoa(bx)+","+itoa(by))
}
