package engine

import (
	"image"
	"slices"
	"testing"
	"time"
)

// A frame that takes longer than the interval must be followed immediately
// by the next animation frame. Exercise the compositor itself, with no event
// loop or new commits to wake it and hide an extra timer wait.
func TestCompositorFrameOverrun(t *testing.T) {
	p := &Page{done: make(chan struct{}), wake: make(chan struct{}, 1)}
	cp := &p.comp
	cp.p = p
	cp.wake = make(chan struct{}, 1)
	ds := &docState{}
	cp.c = &compCommit{ds: ds, w: 1, h: 1, dpr: 1, maxY: 10000}
	cp.anim = scrollAnim{
		on: true, ds: ds, to: 10000,
		start: time.Now().Add(-100 * time.Millisecond), dur: 2 * time.Second,
	}
	type sample struct{ start, end time.Time }
	frames := make(chan sample, 16)
	p.cfg.OnFrame = func(*image.RGBA, image.Rectangle) {
		start := time.Now()
		time.Sleep(2 * frameInterval)
		select {
		case frames <- sample{start, time.Now()}:
		case <-p.done:
		}
	}
	stopped := make(chan struct{})
	go func() {
		cp.run()
		close(stopped)
	}()
	t.Cleanup(func() {
		close(p.done)
		<-stopped
		cp.dropPresented()
	})
	cp.wake <- struct{}{}

	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	var prev time.Time
	var gaps []time.Duration
	for i := 0; i < 10; i++ {
		select {
		case f := <-frames:
			if !prev.IsZero() {
				gaps = append(gaps, f.start.Sub(prev))
			}
			prev = f.end
		case <-timeout.C:
			t.Fatal("compositor stopped producing animation frames")
		}
	}
	// Use the median so an occasional scheduling delay cannot fail the test.
	// The old loop waited a full frameInterval after every slow frame.
	slices.Sort(gaps)
	if gap := gaps[len(gaps)/2]; gap >= frameInterval/2 {
		t.Fatalf("median wait after an overrun = %v, want < %v; gaps %v", gap, frameInterval/2, gaps)
	}
}
