package tab

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
)

// Audio output through the browser (proto/audio.go): the engine opens
// streams with platform.OpenAudio as in one process, and gets these.

const (
	audioOpenWait  = 10 * time.Second
	audioCtlWait   = 5 * time.Second
	audioDrainWait = 30 * time.Second
)

var errAudioGone = errors.New("tab: the browser ended the audio stream")

func (t *tab) openAudio(c platform.AudioConfig) (platform.AudioStream, error) {
	ctx, cancel := context.WithTimeout(context.Background(), audioOpenWait)
	defer cancel()
	v, err := t.mux.Call(ctx, proto.KAudioOutOpen, proto.AudioOutOpen{SampleRate: c.SampleRate, Channels: c.Channels,
		ChannelMask: c.ChannelMask, Name: c.Name, TargetLatency: c.TargetLatency}.Encode())
	if err != nil {
		return nil, fmt.Errorf("%w (the browser: %v)", platform.ErrNoAudio, err)
	}
	rd, err := proto.DecodeAudioOutReady(v.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w (bad answer)", platform.ErrNoAudio)
	}
	cfg := c
	cfg.SampleRate, cfg.Channels, cfg.ChannelMask = rd.SampleRate, rd.Channels, rd.ChannelMask
	a := &audioOut{t: t, id: rd.ID, cfg: cfg, queue: int64(rd.Queue), done: make(chan struct{}), at: time.Now()}
	a.cond = sync.NewCond(&a.mu)
	t.mu.Lock()
	if t.audio == nil {
		t.audio = map[uint32]*audioOut{}
	}
	t.audio[rd.ID] = a
	t.mu.Unlock()
	return a, nil
}

// audioState applies the browser's report on a stream.
func (t *tab) audioState(b []byte) {
	st, err := proto.DecodeAudioOutState(b)
	if err != nil {
		return
	}
	t.mu.Lock()
	a := t.audio[st.ID]
	t.mu.Unlock()
	if a == nil {
		return
	}
	a.mu.Lock()
	a.taken = max(a.taken, min(st.Taken, a.sent)) // never more than sent
	a.played, a.at, a.latency = max(a.played, st.Played), time.Now().Add(-st.Age), st.Latency
	ended := st.Ended
	if ended && a.err == nil {
		a.err = errAudioGone
		if st.Err != "" {
			a.err = fmt.Errorf("%w: %s", errAudioGone, st.Err)
		}
	}
	a.cond.Broadcast()
	a.mu.Unlock()
	if ended {
		a.end()
	}
}

// audioOut is a platform.AudioStream played by the browser.
type audioOut struct {
	t     *tab
	id    uint32
	cfg   platform.AudioConfig
	queue int64 // credit: frames sent and not yet taken, at most
	mu    sync.Mutex
	cond  *sync.Cond
	sent  int64 // frames sent
	taken int64 // frames the browser took from its queue (state)
	// played and at: the browser's play position; latency: its delay
	// from its queue to the speaker.
	played  int64
	at      time.Time
	latency time.Duration
	err     error // set once ended
	closed  bool
	once    sync.Once
	done    chan struct{}
}

func (a *audioOut) end() {
	a.once.Do(func() {
		close(a.done)
		a.t.mu.Lock()
		delete(a.t.audio, a.id)
		a.t.mu.Unlock()
	})
}

func (a *audioOut) Write(p []float32) (int, error) {
	ch := a.cfg.Channels
	if len(p)%ch != 0 {
		return 0, platform.ErrAudioFormat
	}
	n := 0
	for n < len(p) {
		a.mu.Lock()
		for a.err == nil && !a.closed && a.sent-a.taken >= a.queue {
			a.cond.Wait()
		}
		if a.closed {
			a.mu.Unlock()
			return n, platform.ErrAudioClosed
		}
		if a.err != nil {
			err := a.err
			a.mu.Unlock()
			return n, err
		}
		frames := min(int(a.queue-(a.sent-a.taken)), (len(p)-n)/ch, proto.MaxAudioOutChunk/ch)
		a.sent += int64(frames)
		a.mu.Unlock()
		if err := a.t.mux.Notify(proto.KAudioOutData, proto.EncodeAudioOutData(a.id, p[n:n+frames*ch])); err != nil {
			a.fail(err)
			return n, err
		}
		n += frames * ch
	}
	return n, nil
}

func (a *audioOut) fail(err error) {
	a.mu.Lock()
	if a.err == nil {
		a.err = err
	}
	a.cond.Broadcast()
	a.mu.Unlock()
	a.end()
}

func (a *audioOut) Writable() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil || a.closed {
		return 0
	}
	return int(max(a.queue-(a.sent-a.taken), 0))
}

func (a *audioOut) Position() (int64, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.played, a.at
}

func (a *audioOut) Latency() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	pending := time.Duration(a.sent-a.taken) * time.Second / time.Duration(a.cfg.SampleRate)
	return a.latency + pending
}

func (a *audioOut) ctl(op uint8, wait time.Duration) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return platform.ErrAudioClosed
	}
	if err := a.err; err != nil {
		a.mu.Unlock()
		return err
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, err := a.t.mux.Call(ctx, proto.KAudioOutCtl, proto.AudioOutCtl{ID: a.id, Op: op}.Encode())
	return err
}

func (a *audioOut) Pause() error  { return a.ctl(proto.AudioPause, audioCtlWait) }
func (a *audioOut) Resume() error { return a.ctl(proto.AudioResume, audioCtlWait) }

// Flush: the browser drops what it queued and counts it taken (its
// state reaches the tab before the answer).
func (a *audioOut) Flush() error { return a.ctl(proto.AudioFlush, audioCtlWait) }
func (a *audioOut) Drain() error { return a.ctl(proto.AudioDrain, audioDrainWait) }

func (a *audioOut) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()
	err := a.ctl(proto.AudioClose, audioCtlWait)
	a.mu.Lock()
	a.closed = true
	if a.err == nil {
		a.err = platform.ErrAudioClosed
	}
	a.cond.Broadcast()
	a.mu.Unlock()
	a.end()
	return err
}

func (a *audioOut) Done() <-chan struct{} { return a.done }

func (a *audioOut) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return platform.ErrAudioClosed
	}
	return a.err
}

func (a *audioOut) Config() platform.AudioConfig { return a.cfg }
