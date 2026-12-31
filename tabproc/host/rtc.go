package host

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"sync"
	"time"

	"browser/engine"
	"browser/rtc"
	"browser/rtc/ice"
	"browser/rtc/pc"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// Each tab has one bounded service worker. Socket work and ICE parsing never
// run on the mux worker. All agent methods run on this one service worker.
type rtcService struct {
	once sync.Once
	jobs chan rtcJob
}
type rtcJob struct {
	q proto.RTCRequest
	r wire.Responder
}
type rtcEndpoint struct {
	doc                    broker.DocID
	a                      *ice.Agent
	env                    *pc.Env
	cancel                 context.CancelFunc
	ctx                    context.Context
	events                 []ice.Event
	packets                [][]byte
	updates                int
	remoteUfrag, remotePwd string
	servers                []ice.Server
	relayOnly              bool
	relayRequired          bool // opening policy is a floor for later configuration
}

func (t *Tab) rtcEnvironment(id broker.DocID) *pc.Env {
	d, ok := t.net.Docs.Get(id)
	if !ok || d.Origin == "" || d.Sandbox || t.o.Widget != "" {
		return nil
	}
	top, ok := t.net.Docs.Get(d.Top)
	if !ok {
		return nil
	}
	// Secure contexts require a secure ancestor chain, from browser records.
	for a, n := d, 0; ; n++ {
		if n >= 64 || a.URL == nil {
			return nil
		}
		sp := t.net.DocumentAddressSpace(a)
		if e := engine.BrowserRTCEnv(t.o.Profile, a.URL, a.Origin, top.Origin, sp, nil); e == nil {
			return nil
		}
		if a.Parent == 0 {
			break
		}
		var found bool
		a, found = t.net.Docs.Get(a.Parent)
		if !found {
			return nil
		}
	}
	granted := func() bool {
		t.capt.mu.Lock()
		defer t.capt.mu.Unlock()
		g := t.capt.grant
		return g.doc == d.Top && (g.camera || g.microphone)
	}
	return engine.BrowserRTCEnv(t.o.Profile, d.URL, d.Origin, top.Origin, t.net.DocumentAddressSpace(d), granted)
}
func (t *Tab) rtcRequest(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeRTCRequest(m.Payload)
	if err != nil || m.ID == 0 {
		r.Error("invalid RTC request")
		return
	}
	t.rtc.once.Do(func() { t.rtc.jobs = make(chan rtcJob, 64); go t.runRTC() })
	select {
	case t.rtc.jobs <- rtcJob{q, r}:
	default:
		r.Error("RTC queue limit")
	}
}
func (t *Tab) runRTC() {
	agents := map[uint64]*rtcEndpoint{}
	var next uint64
	var budget *rtc.Budget
	traffic := &rtcTraffic{}
	inbound := &rtcTraffic{}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	closeAgent := func(id uint64) {
		e := agents[id]
		if e != nil {
			e.cancel()
			e.a.Close()
			e.env.Budget.Release(rtc.ResPeerConnections, 1)
			delete(agents, id)
		}
	}
	defer func() {
		for id := range agents {
			closeAgent(id)
		}
	}()
	// Aggregate IPC and media limits, per tab, checked before work/copying.
	at := time.Now()
	calls, bytes, received, controls, statCalls := 0, 0, 0, 0, 0
	for {
		select {
		case <-t.Done():
			return
		case now := <-tick.C:
			if now.Sub(at) >= time.Second {
				at = now
				calls = 0
				bytes = 0
				received = 0
				controls = 0
				statCalls = 0
			}
			for id, e := range agents {
				if e.ctx.Err() != nil {
					closeAgent(id)
					continue
				}
				e.a.Poll(now)
				ev := e.a.Events()
				if len(e.events)+len(ev) > 256 {
					closeAgent(id)
					continue
				}
				e.events = append(e.events, ev...)
				for i := 0; i < 256; i++ {
					b, ok := e.a.Receive()
					if !ok {
						break
					}
					if received+b.Len() <= 3<<20 && len(e.packets) < 64 {
						received += b.Len()
						e.packets = append(e.packets, append([]byte(nil), b.Bytes()...))
					}
					b.Release()
				}
			}
		case j := <-t.rtc.jobs:
			q, r := j.q, j.r
			calls++
			bytes += len(q.Data)
			if calls > 12000 || bytes > 3<<20 {
				r.Error("RTC rate limit")
				continue
			}
			if _, ok := t.net.Docs.Get(broker.DocID(q.Doc)); !ok {
				r.Error("RTC document revoked")
				continue
			}
			if q.Op != proto.RTCPoll && q.Op != proto.RTCSend && q.Op != proto.RTCStats {
				controls++
				if controls > 128 {
					r.Error("RTC control rate limit")
					continue
				}
			}
			if q.Op == proto.RTCEnv {
				if t.rtcEnvironment(broker.DocID(q.Doc)) == nil {
					r.Error("RTC disabled")
				} else {
					r.Reply(proto.KRTC, nil)
				}
				continue
			}
			if q.Op == proto.RTCOpen {
				if len(agents) >= proto.RTCMaxAgents {
					r.Error("RTC agent limit")
					continue
				}
				opts, err := proto.DecodeRTCOptions(q.Data)
				if err != nil {
					r.Error("RTC configuration")
					continue
				}
				env := t.rtcEnvironment(broker.DocID(q.Doc))
				if env == nil {
					r.Error("RTC denied")
					continue
				}
				if budget == nil {
					budget = env.Budget
				}
				env.Budget = budget
				if !budget.Charge(rtc.ResPeerConnections, 1) {
					r.Error("RTC process limit")
					continue
				}
				pol := env.Policy()
				pol.RelayOnly = pol.RelayOnly || opts.RelayOnly
				ctx, cancel := t.net.WatchDocument(context.Background(), broker.DocID(q.Doc))
				a, err := ice.NewAgent(ice.Config{Ufrag: opts.Ufrag, Pwd: opts.Pwd, Controlling: opts.Controlling, Servers: opts.Servers, Policy: pol, Net: boundRTCNet(env.Net, traffic, inbound), Clock: env.Clock, Limits: env.Limits, Budget: rtc.NewBudget(env.Budget, rtc.PeerConnectionCaps(env.Limits)), MDNS: env.MDNS})
				if err != nil {
					cancel()
					budget.Release(rtc.ResPeerConnections, 1)
					r.Error("RTC configuration refused")
					continue
				}
				next++
				agents[next] = &rtcEndpoint{doc: broker.DocID(q.Doc), a: a, env: env, ctx: ctx, cancel: cancel, servers: opts.Servers, relayOnly: opts.RelayOnly, relayRequired: opts.RelayOnly}
				r.Reply(proto.KRTC, binary.LittleEndian.AppendUint64(nil, next))
				continue
			}
			e := agents[q.Handle]
			if e == nil || e.doc != broker.DocID(q.Doc) || e.ctx.Err() != nil {
				r.Error("RTC handle revoked")
				continue
			}
			var err error
			switch q.Op {
			case proto.RTCGather:
				pol := e.env.Policy()
				pol.RelayOnly = pol.RelayOnly || e.relayOnly
				e.a.UpdateConfig(e.servers, pol)
				e.a.Gather()
			case proto.RTCRemote, proto.RTCRestart, proto.RTCConfig:
				var o proto.RTCOptions
				o, err = proto.DecodeRTCOptions(q.Data)
				if err == nil {
					// Reapplying SDP in the same ICE generation retains no new
					// generation state. Keep long-lived conferences out of this cap.
					if q.Op != proto.RTCRemote || o.Ufrag != e.remoteUfrag || o.Pwd != e.remotePwd {
						e.updates++
					}
					if e.updates > 256 {
						err = proto.ErrBad
					} else {
						switch q.Op {
						case proto.RTCRemote:
							e.remoteUfrag, e.remotePwd = o.Ufrag, o.Pwd
							e.a.SetRemote(o.Ufrag, o.Pwd, o.Lite)
						case proto.RTCRestart:
							e.a.Restart(o.Ufrag, o.Pwd)
						case proto.RTCConfig:
							pol := e.env.Policy()
							pol.RelayOnly = pol.RelayOnly || e.relayRequired || o.RelayOnly
							e.servers = o.Servers
							e.relayOnly = e.relayRequired || o.RelayOnly
							e.a.UpdateConfig(o.Servers, pol)
						}
					}
				}
			case proto.RTCCandidate:
				if len(q.Data) > 2048 {
					err = proto.ErrBad
				} else {
					var c ice.Candidate
					c, err = ice.ParseCandidate(string(q.Data))
					if err == nil {
						err = e.a.AddRemoteCandidate(c)
					}
				}
			case proto.RTCDone:
				e.a.RemoteCandidatesDone()
			case proto.RTCSend:
				err = e.a.Send(q.Data)
			case proto.RTCClose:
				closeAgent(q.Handle)
			case proto.RTCStats:
				statCalls++
				if statCalls > 256 {
					r.Error("RTC stats rate limit")
					continue
				}
				stats := e.a.Stats()
				start := int(q.Data[0]) * 3
				more := start+3 < len(stats.Local) || start+3 < len(stats.Remote) || start+3 < len(stats.Pairs)
				stats.Local = stats.Local[min(start, len(stats.Local)):min(start+3, len(stats.Local))]
				stats.Remote = stats.Remote[min(start, len(stats.Remote)):min(start+3, len(stats.Remote))]
				stats.Pairs = stats.Pairs[min(start, len(stats.Pairs)):min(start+3, len(stats.Pairs))]
				size := 512
				for _, c := range stats.Local {
					size += rtcCandidateSize(c)
				}
				for _, c := range stats.Remote {
					size += rtcCandidateSize(c)
				}
				for _, pair := range stats.Pairs {
					size += 1024 + rtcCandidateSize(pair.Local) + rtcCandidateSize(pair.Remote)
				}
				if size > proto.RTCMaxMessage {
					r.Error("RTC stats limit")
					continue
				}
				b, encodeErr := json.Marshal(proto.RTCStatsResult{Stats: stats, More: more})
				if encodeErr != nil || len(b) > proto.RTCMaxMessage {
					r.Error("RTC stats limit")
					continue
				}
				r.Reply(proto.KRTC, b)
				continue
			case proto.RTCPoll:
				// Bound encoding before constructing a reply. Each event has bounded
				// candidate strings; packets never exceed the RTC MTU.
				p := min(len(e.packets), 32)
				size := 128
				for _, b := range e.packets[:p] {
					size += (len(b)+2)/3*4 + 8
				}
				n := 0
				for _, ev := range e.events {
					if n == 16 {
						break
					}
					cost := rtcEventSize(ev)
					if size+cost > proto.RTCMaxMessage {
						break
					}
					size += cost
					n++
				}

				b, encodeErr := json.Marshal(proto.RTCPollResult{Events: e.events[:n], Packets: e.packets[:p]})
				if encodeErr != nil || len(b) > proto.RTCMaxMessage {
					r.Error("RTC reply limit")
					closeAgent(q.Handle)
					continue
				}
				e.events = append([]ice.Event(nil), e.events[n:]...)
				e.packets = append([][]byte(nil), e.packets[p:]...)
				r.Reply(proto.KRTC, b)
				continue
			}
			if err != nil {
				r.Error("RTC operation refused")
			} else {
				r.Reply(proto.KRTC, nil)
			}
		}
	}
}

// JSON can escape every input byte as six bytes. Reserve that worst case
// before marshaling events received from ICE/signalling.
func rtcCandidateSize(c ice.Candidate) int {
	return 512 + 6*(len(c.Foundation)+len(c.Protocol)+len(c.Host)+len(c.TCPType)+len(c.RelayProtocol)+len(c.URL)+len(c.Ufrag))
}
func rtcEventSize(e ice.Event) int {
	n := 256 + 6*(len(e.Message)+len(e.URL)) + rtcCandidateSize(e.Local) + rtcCandidateSize(e.Remote)
	if e.Candidate != nil {
		n += rtcCandidateSize(*e.Candidate)
	}
	return n
}
