package tab

import (
	"errors"
	"net"
	"testing"
	"time"

	"browser/platform"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// audioPair connects a tab to a fake browser whose handler is h.
func audioPair(t *testing.T, h func(*wire.Mux, wire.Msg, wire.Responder)) (*tab, *wire.Mux) {
	t.Helper()
	a, b := net.Pipe()
	tb := &tab{muxReady: make(chan struct{})}
	tb.mux = wire.NewMux(wire.NewStreamConn(a), tb.handle, wire.MuxOptions{})
	close(tb.muxReady)
	var br *wire.Mux
	ready := make(chan struct{})
	br = wire.NewMux(wire.NewStreamConn(b), func(m wire.Msg, r wire.Responder) { <-ready; h(br, m, r) }, wire.MuxOptions{})
	close(ready)
	t.Cleanup(func() { tb.mux.Close(); br.Close() })
	return tb, br
}

func ready(id uint32) []byte {
	return proto.AudioOutReady{ID: id, SampleRate: 48000, Channels: 1, Queue: 4800}.Encode()
}

var mono = platform.AudioConfig{SampleRate: 48000, Channels: 1}

// The browser's report that a stream ended can overtake its answer to
// the open: the stream still ends, with the platform's error.
func TestAudioEndBeforeOpenAnswer(t *testing.T) {
	tb, _ := audioPair(t, func(br *wire.Mux, m wire.Msg, r wire.Responder) {
		if m.Kind == proto.KAudioOutOpen {
			br.Notify(proto.KAudioOutState, proto.AudioOutState{ID: 7, Ended: true, Code: proto.AudioErrLost, Err: "device unplugged"}.Encode())
			time.Sleep(100 * time.Millisecond) // the report is handled first
			r.Reply(proto.KAudioOutOpen, ready(7))
		}
	})
	s, err := tb.openAudio(mono)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
	}
	if _, err := s.Write(make([]float32, 10)); !errors.Is(err, platform.ErrAudioLost) {
		t.Errorf("write: %v", err)
	}
	if !errors.Is(s.Err(), platform.ErrAudioLost) {
		t.Errorf("Err: %v", s.Err())
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close of an ended stream: %v", err)
	}
	if _, err := tb.openAudio(platform.AudioConfig{SampleRate: 1, Channels: 1}); !errors.Is(err, platform.ErrAudioFormat) {
		t.Errorf("bad format: %v", err)
	}
}

// A Write waiting for credit returns when the stream closes (with
// ErrAudioClosed) or when the browser's connection ends.
func TestAudioWriteUnblocks(t *testing.T) {
	tb, _ := audioPair(t, func(br *wire.Mux, m wire.Msg, r wire.Responder) {
		switch m.Kind {
		case proto.KAudioOutOpen:
			r.Reply(proto.KAudioOutOpen, ready(1))
		case proto.KAudioOutCtl:
			c, _ := proto.DecodeAudioOutCtl(m.Payload)
			if c.Op == proto.AudioDrain {
				r.Error(platform.ErrAudioClosed.Error())
				return
			}
			r.Reply(proto.KAudioOutCtl, proto.AudioOutState{ID: 1, Ended: c.Op == proto.AudioClose}.Encode())
		}
	})
	for _, how := range []string{"close", "disconnect"} {
		s, err := tb.openAudio(mono)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := s.Write(make([]float32, 48000)); done <- err }() // beyond the credit: waits
		time.Sleep(100 * time.Millisecond)
		select {
		case err := <-done:
			t.Fatalf("%s: write returned early: %v", how, err)
		default:
		}
		want := platform.ErrAudioClosed
		if how == "close" {
			if err := s.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
			if err := s.Close(); err != nil {
				t.Errorf("second close: %v", err)
			}
		} else {
			tb.mux.Close()
			tb.failAudio() // as Main does once the connection is done
			want = errAudioGone
		}
		select {
		case err := <-done:
			if !errors.Is(err, want) {
				t.Errorf("%s: write: %v", how, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: write still waiting", how)
		}
		if how == "close" {
			if err := s.Drain(); !errors.Is(err, platform.ErrAudioClosed) {
				t.Errorf("drain after close: %v", err)
			}
		}
	}
}

// An error from the browser that names the platform's sentinel maps to
// it.
func TestAudioCtlErrors(t *testing.T) {
	tb, _ := audioPair(t, func(br *wire.Mux, m wire.Msg, r wire.Responder) {
		switch m.Kind {
		case proto.KAudioOutOpen:
			r.Reply(proto.KAudioOutOpen, ready(1))
		case proto.KAudioOutCtl:
			r.Error(platform.ErrAudioClosed.Error())
		}
	})
	s, err := tb.openAudio(mono)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(); !errors.Is(err, platform.ErrAudioClosed) {
		t.Errorf("drain: %v", err)
	}
}
