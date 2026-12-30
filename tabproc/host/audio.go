package host

// The tab's sound (proto/audio.go): the browser opens the streams on
// the system's audio and plays the samples the tab sends, within the
// credit it grants. The tab names nothing in the system's mixer but the
// browser's names, and cannot queue more than its credit.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"browser/internal/brand"
	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	// audioQueueMin, audioQueueMax: a stream's credit, in time.
	audioQueueMin = 200 * time.Millisecond
	audioQueueMax = 2 * time.Second
	// audioQueueSamples bounds a stream's credit in samples: 1 MiB of
	// the browser's memory per stream, 8 per tab.
	audioQueueSamples = 256 << 10
	// audioTick: how often the play position goes to the tab.
	audioTick = 100 * time.Millisecond
	// audioSlice: the longest device write (a flush drops the rest of
	// the chunk being written).
	audioSlice = 20 * time.Millisecond
)

type audioOutState struct {
	mu      sync.Mutex
	streams map[uint32]*audioOutStream
	opening int // opens in progress (they count against the limit)
	next    uint32
	ended   bool // the tab ended: no more streams
}

type audioOutStream struct {
	t     *Tab
	id    uint32
	s     platform.AudioStream
	rate  int
	ch    int
	queue int // frames
	mu    sync.Mutex
	// chunks waiting for the device; queued counts their frames plus the
	// chunk being written.
	chunks  [][]float32
	queued  int
	taken   int64
	flushes uint64 // counts flushes: a chunk popped before one is dropped
	wake    chan struct{}
	stop    chan struct{}
	once    sync.Once
	idle    *sync.Cond // queued reached 0 (Drain)
	// draining, ctlBusy: one Drain and one other control at a time, each
	// held until the device's call returns (Close needs neither).
	draining, ctlBusy chan struct{}
	reportMu          sync.Mutex // one report at a time, in order
	quiet             []float32  // silence played while the tab is muted (play)
}

// audioName: the tab may only use the names the engine uses.
func audioName(n string) string {
	if n == brand.Name+" call" {
		return n
	}
	return brand.Name
}

func (t *Tab) audioOutOpen(b []byte, r wire.Responder) {
	req, err := proto.DecodeAudioOutOpen(b)
	if err != nil {
		r.Error("bad audio request")
		return
	}
	as := &t.audio
	as.mu.Lock()
	if as.ended || len(as.streams)+as.opening >= proto.MaxAudioOut {
		as.mu.Unlock()
		r.Error("too many audio streams")
		return
	}
	as.opening++
	as.mu.Unlock()
	go func() { // the system's audio may take a while
		cfg := platform.AudioConfig{SampleRate: req.SampleRate, Channels: req.Channels, ChannelMask: req.ChannelMask,
			Name: audioName(req.Name), TargetLatency: req.TargetLatency}
		open := t.o.OpenAudio
		if open == nil {
			open = func(c platform.AudioConfig) (platform.AudioStream, error) {
				s, _, err := platform.OpenAudioOrSilent(c)
				return s, err
			}
		}
		s, err := open(cfg)
		as.mu.Lock()
		as.opening--
		if err == nil && as.ended {
			err = errors.New("the tab ended")
		}
		if err != nil {
			as.mu.Unlock()
			if s != nil {
				s.Close()
			}
			r.Error("audio: " + err.Error())
			return
		}
		got := s.Config()
		if got.SampleRate < 8000 || got.SampleRate > 192000 || got.Channels < 1 || got.Channels > 8 {
			got = cfg // a backend that does not say: what was asked
		}
		q := int(max(audioQueueMin, 2*req.TargetLatency).Seconds() * float64(got.SampleRate))
		q = min(q, int(audioQueueMax.Seconds()*float64(got.SampleRate)), audioQueueSamples/got.Channels)
		as.next++
		if as.next == 0 {
			as.next = 1
		}
		st := &audioOutStream{t: t, id: as.next, s: s, rate: got.SampleRate, ch: got.Channels, queue: q,
			wake: make(chan struct{}, 1), stop: make(chan struct{}),
			draining: make(chan struct{}, 1), ctlBusy: make(chan struct{}, 1)}
		st.idle = sync.NewCond(&st.mu)
		if as.streams == nil {
			as.streams = map[uint32]*audioOutStream{}
		}
		as.streams[st.id] = st
		as.mu.Unlock()
		if r.Reply(proto.KAudioOutOpen, proto.AudioOutReady{ID: st.id, SampleRate: got.SampleRate, Channels: got.Channels,
			ChannelMask: got.ChannelMask, Queue: q}.Encode()) != nil {
			st.close()
			return
		}
		go st.play()
		go st.reports()
	}()
}

func (t *Tab) audioOutStream(id uint32) *audioOutStream {
	t.audio.mu.Lock()
	defer t.audio.mu.Unlock()
	return t.audio.streams[id]
}

// audioOutData queues samples; more than the credit, or samples for a
// stream the tab never had, end the tab (a stream that just ended is
// ignored).
func (t *Tab) audioOutData(b []byte) error {
	d, err := proto.DecodeAudioOutData(b)
	if err != nil {
		return fmt.Errorf("host: bad audio data: %w", err)
	}
	t.audio.mu.Lock()
	st, known := t.audio.streams[d.ID], d.ID <= t.audio.next
	t.audio.mu.Unlock()
	if st == nil {
		if !known {
			return errors.New("host: audio data for no stream")
		}
		return nil
	}
	if len(d.Samples)%st.ch != 0 {
		return errors.New("host: audio data of partial frames")
	}
	frames := len(d.Samples) / st.ch
	st.mu.Lock()
	if st.queued+frames > st.queue {
		st.mu.Unlock()
		return errors.New("host: audio beyond its credit")
	}
	st.chunks = append(st.chunks, d.Samples)
	st.queued += frames
	st.mu.Unlock()
	select {
	case st.wake <- struct{}{}:
	default:
	}
	return nil
}

// play writes the queued samples to the device (its Write blocks), a
// slice at a time.
func (st *audioOutStream) play() {
	slice := max(int(audioSlice.Seconds()*float64(st.rate)), 1) * st.ch
	for {
		st.mu.Lock()
		var c []float32
		if len(st.chunks) > 0 {
			c = st.chunks[0]
			st.chunks[0] = nil
			st.chunks = st.chunks[1:]
		}
		gen := st.flushes
		st.mu.Unlock()
		if c == nil {
			select {
			case <-st.wake:
			case <-st.s.Done():
				st.end(st.s.Err())
				return
			case <-st.stop:
				return
			}
			continue
		}
		for len(c) > 0 {
			st.mu.Lock()
			flushed := st.flushes != gen
			st.mu.Unlock()
			n := min(len(c), slice)
			var err error
			if !flushed {
				_, err = st.s.Write(st.filter(c[:n]))
			} else {
				n = len(c) // flushed while it was written: the rest goes too
			}
			st.mu.Lock()
			st.queued -= n / st.ch
			st.taken += int64(n / st.ch)
			if st.queued == 0 {
				st.idle.Broadcast()
			}
			st.mu.Unlock()
			if err != nil {
				st.end(err)
				return
			}
			c = c[n:]
		}
	}
}

// filter is what the device plays of samples: silence while the
// browser's autoplay gate holds the tab's sound back (autoplay.go; not
// audible either), else as the tab mute and audible watch make it.
func (st *audioOutStream) filter(samples []float32) []float32 {
	if st.t.soundAllowed() {
		return st.t.audible.Filter(samples, &st.quiet, st.t.o.OnAudible)
	}
	if cap(st.quiet) < len(samples) {
		st.quiet = make([]float32, len(samples))
	}
	q := st.quiet[:len(samples)]
	clear(q)
	return q
}

// reports sends the play position while the stream is open, also while
// a device write blocks.
func (st *audioOutStream) reports() {
	tick := time.NewTicker(audioTick)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			st.report(false, nil)
		case <-st.stop:
			return
		}
	}
}

func (st *audioOutStream) state(ended bool, err error) proto.AudioOutState {
	st.mu.Lock()
	taken := st.taken
	st.mu.Unlock()
	s := proto.AudioOutState{ID: st.id, Taken: taken, Ended: ended}
	if !ended {
		played, at := st.s.Position()
		s.Played, s.Age, s.Latency = max(played, 0), max(time.Since(at), 0), max(st.s.Latency(), 0)
	}
	if err != nil {
		s.Err, s.Code = err.Error(), audioErrCode(err)
	}
	return s
}

func audioErrCode(err error) uint8 {
	switch {
	case errors.Is(err, platform.ErrAudioLost):
		return proto.AudioErrLost
	case errors.Is(err, platform.ErrAudioClosed):
		return proto.AudioErrClosed
	}
	return 0
}

func (st *audioOutStream) report(ended bool, err error) {
	st.reportMu.Lock()
	defer st.reportMu.Unlock()
	st.t.mux.Notify(proto.KAudioOutState, st.state(ended, err).Encode())
}

// end closes the stream after a device error and tells the tab.
func (st *audioOutStream) end(err error) {
	st.close()
	st.report(true, err)
}

func (st *audioOutStream) close() {
	st.once.Do(func() {
		t := st.t
		t.audio.mu.Lock()
		delete(t.audio.streams, st.id)
		t.audio.mu.Unlock()
		close(st.stop)
		st.s.Close() // a Write in progress returns
		st.mu.Lock()
		st.chunks, st.queued = nil, 0
		st.idle.Broadcast()
		st.mu.Unlock()
	})
}

// flush drops the samples not yet given to the device (they count as
// taken; the chunk being written stops at its next slice), then the
// device's.
func (st *audioOutStream) flush() error {
	st.mu.Lock()
	n := 0
	for _, c := range st.chunks {
		n += len(c) / st.ch
	}
	st.chunks = nil
	st.flushes++
	st.queued -= n
	st.taken += int64(n)
	if st.queued == 0 {
		st.idle.Broadcast()
	}
	st.mu.Unlock()
	return st.s.Flush()
}

// drain waits until the queue is empty, then for the device; a
// canceled call stops waiting for the queue.
func (st *audioOutStream) drain(canceled <-chan struct{}) error {
	stopWake := make(chan struct{})
	defer close(stopWake)
	go func() { // wakes the wait below on cancel or close
		select {
		case <-canceled:
		case <-st.stop:
		case <-stopWake:
			return
		}
		st.mu.Lock()
		st.idle.Broadcast()
		st.mu.Unlock()
	}()
	st.mu.Lock()
	for st.queued > 0 {
		select {
		case <-st.stop:
			st.mu.Unlock()
			return platform.ErrAudioClosed
		case <-canceled:
			st.mu.Unlock()
			return context.Canceled
		default:
		}
		st.idle.Wait()
	}
	st.mu.Unlock()
	return st.s.Drain()
}

func (t *Tab) audioOutCtl(m wire.Msg, r wire.Responder) error {
	if m.ID == 0 {
		return errors.New("host: audio control as a notification") // each one would hold a goroutine unanswered
	}
	c, err := proto.DecodeAudioOutCtl(m.Payload)
	if err != nil {
		r.Error("bad audio control")
		return nil
	}
	st := t.audioOutStream(c.ID)
	if st == nil {
		r.Error(platform.ErrAudioClosed.Error())
		return nil
	}
	if c.Op == proto.AudioClose {
		st.close()
		r.Reply(proto.KAudioOutCtl, st.state(true, platform.ErrAudioClosed).Encode())
		return nil
	}
	slot := st.ctlBusy
	if c.Op == proto.AudioDrain {
		slot = st.draining
	}
	select {
	case slot <- struct{}{}:
	default:
		r.Error("audio control busy") // one at a time: a tab cannot pile them up
		return nil
	}
	go func() { // Drain and the device's calls block
		defer func() { <-slot }() // only once the device's call returned
		var err error
		switch c.Op {
		case proto.AudioPause:
			err = st.s.Pause()
		case proto.AudioResume:
			err = st.s.Resume()
		case proto.AudioFlush:
			err = st.flush()
		case proto.AudioDrain:
			err = st.drain(r.Canceled())
		}
		if err != nil {
			r.Error(err.Error())
			return
		}
		// the answer carries the new credit and position
		r.Reply(proto.KAudioOutCtl, st.state(false, nil).Encode())
	}()
	return nil
}

// SetAudioMuted mutes or unmutes the tab's sound in the browser, as
// engine.Page.SetAudioMuted: the tab keeps playing and is not told.
func (t *Tab) SetAudioMuted(muted bool) { t.audible.SetMuted(muted) }

// AudioMuted reports the tab's mute (Options.Mute's, if set).
func (t *Tab) AudioMuted() bool { return t.audible.Muted() }

// Audible reports whether the tab's sound plays now (Options.OnAudible).
func (t *Tab) Audible() bool { return t.audible.Audible() }

// closeAudioOut closes every stream: the tab ended.
func (t *Tab) closeAudioOut() {
	defer t.audible.Stop(t.o.OnAudible) // after the last write: not audible
	t.audio.mu.Lock()
	t.audio.ended = true
	var all []*audioOutStream
	for _, st := range t.audio.streams {
		all = append(all, st)
	}
	t.audio.mu.Unlock()
	for _, st := range all {
		st.close()
	}
}
