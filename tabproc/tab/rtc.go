package tab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"time"

	"browser/rtc"
	"browser/rtc/ice"
	"browser/rtc/pc"
	"browser/tabproc/proto"
)

// remoteICE implements the existing ICE boundary. It has no sockets. DTLS,
// SRTP, SCTP, capture tracks and codecs keep their existing tab-side paths.
type remoteICE struct {
	t           *tab
	doc, handle uint64
	events      []ice.Event
	packets     [][]byte
	closed      bool
}

func (t *tab) rtcCall(q proto.RTCRequest) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := t.mux.Call(ctx, proto.KRTC, q.Encode())
	return m.Payload, err
}
func (t *tab) rtcEnvironment(doc uint64) *pc.Env {
	if _, err := t.rtcCall(proto.RTCRequest{Doc: doc, Op: proto.RTCEnv}); err != nil {
		return nil
	}
	return &pc.Env{Clock: rtc.SystemClock, Limits: rtc.DefaultLimits(), NewICE: func(c ice.Config) (pc.ICEAgent, error) {
		b, err := json.Marshal(proto.RTCOptions{Ufrag: c.Ufrag, Pwd: c.Pwd, Controlling: c.Controlling, Servers: c.Servers, RelayOnly: c.Policy.RelayOnly})
		if err != nil {
			return nil, err
		}
		b, err = t.rtcCall(proto.RTCRequest{Doc: doc, Op: proto.RTCOpen, Data: b})
		if err != nil {
			return nil, err
		}
		if len(b) != 8 {
			return nil, proto.ErrBad
		}
		return &remoteICE{t: t, doc: doc, handle: binary.LittleEndian.Uint64(b)}, nil
	}}
}
func (a *remoteICE) call(op byte, data []byte) ([]byte, error) {
	if a.closed {
		return nil, rtc.ErrClosed
	}
	return a.t.rtcCall(proto.RTCRequest{Doc: a.doc, Handle: a.handle, Op: op, Data: data})
}
func (a *remoteICE) options(op byte, o proto.RTCOptions) {
	b, _ := json.Marshal(o)
	if _, err := a.call(op, b); err != nil {
		a.failed()
	}
}
func (a *remoteICE) Gather() {
	if _, err := a.call(proto.RTCGather, nil); err != nil {
		a.failed()
	}
}
func (a *remoteICE) SetRemote(u, p string, l bool) {
	a.options(proto.RTCRemote, proto.RTCOptions{Ufrag: u, Pwd: p, Lite: l})
}
func (a *remoteICE) Restart(u, p string) {
	a.options(proto.RTCRestart, proto.RTCOptions{Ufrag: u, Pwd: p})
}
func (a *remoteICE) UpdateConfig(s []ice.Server, p rtc.Policy) {
	a.options(proto.RTCConfig, proto.RTCOptions{Servers: s, RelayOnly: p.RelayOnly})
}
func (a *remoteICE) AddRemoteCandidate(c ice.Candidate) error {
	_, err := a.call(proto.RTCCandidate, []byte(c.String()))
	return err
}
func (a *remoteICE) RemoteCandidatesDone() { a.call(proto.RTCDone, nil) }
func (a *remoteICE) Send(b []byte) error   { _, err := a.call(proto.RTCSend, b); return err }
func (a *remoteICE) Poll(now time.Time) time.Time {
	if a.closed {
		return time.Time{}
	}
	b, err := a.call(proto.RTCPoll, nil)
	if err != nil {
		a.failed()
		return time.Time{}
	}
	var v proto.RTCPollResult
	if len(b) > proto.RTCMaxMessage || json.Unmarshal(b, &v) != nil {
		a.failed()
		return time.Time{}
	}
	a.events = append(a.events, v.Events...)
	a.packets = append(a.packets, v.Packets...)
	return now.Add(10 * time.Millisecond)
}
func (a *remoteICE) Events() []ice.Event { v := a.events; a.events = nil; return v }
func (a *remoteICE) Receive() (*rtc.Buffer, bool) {
	if len(a.packets) == 0 {
		return nil, false
	}
	v := a.packets[0]
	a.packets = a.packets[1:]
	b := rtc.GetBuffer()
	copy(b.Space(), v)
	b.SetLen(len(v))
	return b, true
}
func (a *remoteICE) Stats() ice.Stats {
	result := ice.Stats{Selected: -1}
	for i := 0; i < 256; i++ {
		b, err := a.call(proto.RTCStats, []byte{byte(i)})
		if err != nil {
			break
		}
		var v proto.RTCStatsResult
		if len(b) > proto.RTCMaxMessage || json.Unmarshal(b, &v) != nil {
			break
		}
		result.Selected = v.Stats.Selected
		result.Controlling = v.Stats.Controlling
		result.Dropped = v.Stats.Dropped
		result.Local = append(result.Local, v.Stats.Local...)
		result.Remote = append(result.Remote, v.Stats.Remote...)
		result.Pairs = append(result.Pairs, v.Stats.Pairs...)
		if !v.More {
			break
		}
	}
	return result
}
func (a *remoteICE) failed() {
	a.events = append(a.events, ice.Event{Kind: ice.EventConnectionState, Connection: ice.StateFailed})
}
func (a *remoteICE) Close() {
	if !a.closed {
		a.call(proto.RTCClose, nil)
		a.closed = true
		a.events = nil
		a.packets = nil
	}
}
