// Package audible watches a tab's audio output for sound (Chromium's
// "audible" tab state) and applies the tab mute to it: the samples
// written while muted become silence, without the page noticing (its
// playback, clocks, muted and volume stay as they are).
//
// The engine uses it for pages in the browser's process
// (engine/media_audio.go) and the tab host for tab processes
// (tabproc/host/audio.go), where the browser watches and mutes what it
// plays itself, whatever the tab process claims.
package audible

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Threshold is the sample peak above which output counts as sound
	// (about -72 dBFS, Chromium's AudioStreamMonitor threshold).
	Threshold = 2.5e-4
	// HoldOff is how long output must stay silent before the tab is
	// reported not audible (Chromium: 2 s).
	HoldOff = 2 * time.Second
	check   = 250 * time.Millisecond
)

// Monitor is one tab's audible state and mute. The zero value is ready;
// its methods are safe from any goroutine. Report callbacks run on the
// caller's goroutine (the first sound) or a timer's (the end of sound),
// one at a time and in order; they must not call the monitor.
type Monitor struct {
	muted    atomic.Bool
	shared   *atomic.Bool // ShareMute: the mute in effect instead of muted
	lastLoud atomic.Int64 // UnixNano of the last non-silent write
	audible  atomic.Bool

	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
	// reportMu delivers the reports in the order of the changes: taken
	// under mu at a change, held until its report returned.
	reportMu sync.Mutex
}

// ShareMute makes mute the monitor's mute state (SetMuted and Muted
// use it): one flag for monitors that follow each other, such as the
// processes of one tab, so a mute applies to a monitor from its first
// write. Call it before any other method.
func (m *Monitor) ShareMute(mute *atomic.Bool) { m.shared = mute }

func (m *Monitor) mute() *atomic.Bool {
	if m.shared != nil {
		return m.shared
	}
	return &m.muted
}

// SetMuted mutes or unmutes the output that passes Filter.
func (m *Monitor) SetMuted(muted bool) { m.mute().Store(muted) }

// Muted reports the mute state.
func (m *Monitor) Muted() bool { return m.mute().Load() }

// Audible reports whether the tab produces sound now.
func (m *Monitor) Audible() bool { return m.audible.Load() }

// LastLoud is when the tab last produced sound (zero: never; now while
// it is audible).
func (m *Monitor) LastLoud() time.Time {
	if m.audible.Load() {
		return time.Now()
	}
	if ns := m.lastLoud.Load(); ns != 0 {
		return time.Unix(0, ns)
	}
	return time.Time{}
}

// SetLastLoud records sound at t without reporting it (tests of the
// callers' policies on recent sound).
func (m *Monitor) SetLastLoud(t time.Time) { m.lastLoud.Store(t.UnixNano()) }

// Filter watches samples about to be played and returns what to play:
// samples itself, or silence of the same length (in *quiet, reused)
// while muted. Sound is noted, and reported audible, muted or not.
func (m *Monitor) Filter(samples []float32, quiet *[]float32, report func(bool)) []float32 {
	for _, v := range samples {
		if v > Threshold || v < -Threshold {
			m.noteLoud(report)
			break
		}
	}
	if !m.Muted() {
		return samples
	}
	if cap(*quiet) < len(samples) {
		*quiet = make([]float32, len(samples))
	}
	q := (*quiet)[:len(samples)]
	clear(q)
	return q
}

// noteLoud records sound; the first after a silence reports audible and
// starts the hold-off check.
func (m *Monitor) noteLoud(report func(bool)) {
	m.lastLoud.Store(time.Now().UnixNano())
	if m.audible.Load() {
		return
	}
	m.mu.Lock()
	if m.stopped || m.audible.Load() {
		m.mu.Unlock()
		return
	}
	m.audible.Store(true)
	var tick func()
	tick = func() {
		m.mu.Lock()
		if m.stopped || !m.audible.Load() {
			m.mu.Unlock()
			return
		}
		if time.Since(time.Unix(0, m.lastLoud.Load())) < HoldOff {
			m.timer = time.AfterFunc(check, tick)
			m.mu.Unlock()
			return
		}
		m.audible.Store(false)
		m.reportMu.Lock()
		m.mu.Unlock()
		if report != nil {
			report(false)
		}
		m.reportMu.Unlock()
	}
	m.timer = time.AfterFunc(check, tick)
	m.reportMu.Lock()
	m.mu.Unlock()
	if report != nil {
		report(true)
	}
	m.reportMu.Unlock()
}

// Stop ends the monitoring (the tab closed or its process ended),
// reporting not audible if it was. Later sound is not reported.
func (m *Monitor) Stop(report func(bool)) {
	m.mu.Lock()
	m.stopped = true
	if m.timer != nil {
		m.timer.Stop()
	}
	was := m.audible.Swap(false)
	m.reportMu.Lock()
	m.mu.Unlock()
	if was && report != nil {
		report(false)
	}
	m.reportMu.Unlock()
}
