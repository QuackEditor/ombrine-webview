package audible

import (
	"sync"
	"testing"
	"time"
)

func TestMonitor(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var reports []bool
	report := func(on bool) { mu.Lock(); reports = append(reports, on); mu.Unlock() }
	var m Monitor
	var quiet []float32
	if out := m.Filter(make([]float32, 80), &quiet, report); len(out) != 80 || m.Audible() || !m.LastLoud().IsZero() {
		t.Fatal("silence reported audible")
	}
	loud := make([]float32, 80)
	for i := range loud {
		loud[i] = 0.5
	}
	if out := m.Filter(loud, &quiet, report); &out[0] != &loud[0] {
		t.Fatal("unmuted samples were copied")
	}
	m.SetMuted(true)
	out := m.Filter(loud, &quiet, report)
	if len(out) != 80 || out[0] != 0 || out[79] != 0 || loud[0] != 0.5 {
		t.Fatal("muted output is not silence, or the input changed")
	}
	if !m.Audible() || time.Since(m.LastLoud()) > time.Second {
		t.Fatal("sound while muted not audible")
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.Audible() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if m.Audible() {
		t.Fatal("still audible after the hold-off")
	}
	m.Filter(loud, &quiet, report)
	m.Stop(report)
	m.Filter(loud, &quiet, report) // after Stop: not reported
	if m.Audible() {
		t.Fatal("audible after Stop")
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []bool{true, false, true, false}; len(reports) != len(want) || reports[0] != want[0] || reports[1] != want[1] || reports[2] != want[2] || reports[3] != want[3] {
		t.Fatalf("reports %v, want %v", reports, want)
	}
}
