package proto

import (
	"math"
	"testing"
	"time"
)

func TestAudioOutRoundTrip(t *testing.T) {
	o := AudioOutOpen{SampleRate: 48000, Channels: 2, ChannelMask: 3, Name: "Ombrine", TargetLatency: 50 * time.Millisecond}
	if got, err := DecodeAudioOutOpen(o.Encode()); err != nil || got != o {
		t.Fatalf("open: %+v %v", got, err)
	}
	rd := AudioOutReady{ID: 3, SampleRate: 44100, Channels: 1, Queue: 9000}
	if got, err := DecodeAudioOutReady(rd.Encode()); err != nil || got != rd {
		t.Fatalf("ready: %+v %v", got, err)
	}
	c := AudioOutCtl{ID: 3, Op: AudioDrain}
	if got, err := DecodeAudioOutCtl(c.Encode()); err != nil || got != c {
		t.Fatalf("ctl: %+v %v", got, err)
	}
	st := AudioOutState{ID: 3, Taken: 100, Played: 50, Age: time.Millisecond, Latency: 40 * time.Millisecond, Ended: true, Code: AudioErrLost, Err: "lost"}
	if got, err := DecodeAudioOutState(st.Encode()); err != nil || got != st {
		t.Fatalf("state: %+v %v", got, err)
	}
	in := []float32{0, 0.5, -0.5, 2, float32(math.NaN()), float32(math.Inf(-1))}
	d, err := DecodeAudioOutData(EncodeAudioOutData(3, in))
	want := []float32{0, 0.5, -0.5, 1, 0, -1}
	if err != nil || d.ID != 3 || len(d.Samples) != len(want) {
		t.Fatalf("data: %+v %v", d, err)
	}
	for i := range want {
		if d.Samples[i] != want[i] {
			t.Errorf("sample %d: %v, want %v", i, d.Samples[i], want[i])
		}
	}
	if d, _ := DecodeAudioOutData(EncodeAudioOutData(1, make([]float32, MaxAudioOutChunk+5))); len(d.Samples) != MaxAudioOutChunk {
		t.Errorf("chunk not bounded: %d", len(d.Samples))
	}
}

func TestAudioOutRejects(t *testing.T) {
	bad := map[string]error{}
	_, bad["rate"] = DecodeAudioOutOpen(AudioOutOpen{SampleRate: 1000, Channels: 2}.Encode())
	_, bad["channels"] = DecodeAudioOutOpen(AudioOutOpen{SampleRate: 48000, Channels: 9}.Encode())
	_, bad["latency"] = DecodeAudioOutOpen(AudioOutOpen{SampleRate: 48000, Channels: 2, TargetLatency: time.Hour}.Encode())
	_, bad["ready id"] = DecodeAudioOutReady(AudioOutReady{SampleRate: 48000, Channels: 2, Queue: 10}.Encode())
	_, bad["ready queue"] = DecodeAudioOutReady(AudioOutReady{ID: 1, SampleRate: 48000, Channels: 2, Queue: 48000 * 11}.Encode())
	_, bad["ctl op"] = DecodeAudioOutCtl(AudioOutCtl{ID: 1, Op: 99}.Encode())
	_, bad["ctl id"] = DecodeAudioOutCtl(AudioOutCtl{Op: AudioPause}.Encode())
	_, bad["state negative"] = DecodeAudioOutState(AudioOutState{ID: 1, Taken: -1}.Encode())
	_, bad["data id"] = DecodeAudioOutData(EncodeAudioOutData(0, []float32{1}))
	_, bad["data empty"] = DecodeAudioOutData(EncodeAudioOutData(1, nil))
	_, bad["data short"] = DecodeAudioOutData(EncodeAudioOutData(1, []float32{1, 2})[:11])
	_, bad["data huge count"] = DecodeAudioOutData([]byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0x7f})
	// a count that wraps a 32-bit int: 4*n+8 == 16 there
	_, bad["data wrapping count"] = DecodeAudioOutData([]byte{1, 0, 0, 0, 2, 0, 0, 0xc0, 0, 0, 0, 0, 0, 0, 0, 0})
	_, bad["state code"] = DecodeAudioOutState(AudioOutState{ID: 1, Code: 9}.Encode())
	for name, err := range bad {
		if err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
}

func FuzzDecodeAudioOutData(f *testing.F) {
	f.Add(EncodeAudioOutData(1, []float32{0.5, -0.5}))
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := DecodeAudioOutData(b)
		if err != nil {
			return
		}
		if len(d.Samples) > MaxAudioOutChunk {
			t.Fatal("unbounded")
		}
		for _, v := range d.Samples {
			if !(v >= -1 && v <= 1) {
				t.Fatalf("sample %v", v)
			}
		}
	})
}
