package proto

import (
	"browser/rtc"
	"browser/rtc/ice"
	"browser/tabproc/wire"
	"encoding/json"
)

const (
	RTCEnv byte = iota + 1
	RTCOpen
	RTCGather
	RTCRemote
	RTCCandidate
	RTCDone
	RTCRestart
	RTCConfig
	RTCPoll
	RTCSend
	RTCClose
	RTCStats
	RTCMaxMessage = 96 << 10
	RTCMaxAgents  = 64
)

// RTCRequest never carries an origin, profile, address to send to, or policy.
// Send operates only on the browser ICE agent's consent-checked selected pair.
type RTCRequest struct {
	Doc, Handle uint64
	Op          byte
	Data        []byte
}

func (q RTCRequest) Encode() []byte {
	var w wire.Writer
	w.U64(q.Doc)
	w.U64(q.Handle)
	w.U8(q.Op)
	w.Bytes(q.Data)
	return w.Out()
}
func DecodeRTCRequest(b []byte) (RTCRequest, error) {
	if len(b) > RTCMaxMessage {
		return RTCRequest{}, ErrBad
	}
	r := wire.NewReader(b)
	q := RTCRequest{Doc: r.U64(), Handle: r.U64(), Op: r.U8(), Data: r.Bytes(RTCMaxMessage - 21)}
	if r.Done() != nil || q.Doc == 0 || q.Op < RTCEnv || q.Op > RTCStats {
		return q, ErrBad
	}
	if q.Op == RTCEnv || q.Op == RTCOpen {
		if q.Handle != 0 {
			return q, ErrBad
		}
	} else if q.Handle == 0 {
		return q, ErrBad
	}
	switch q.Op {
	case RTCStats:
		if len(q.Data) != 1 {
			return q, ErrBad
		}
	case RTCEnv, RTCGather, RTCDone, RTCPoll, RTCClose:
		if len(q.Data) != 0 {
			return q, ErrBad
		}
	case RTCSend:
		if len(q.Data) == 0 || len(q.Data) > rtc.BufferSize {
			return q, ErrBad
		}
	default:
		if len(q.Data) > 24<<10 {
			return q, ErrBad
		}
	}
	return q, nil
}

type RTCOptions struct {
	Ufrag, Pwd                   string
	Controlling, Lite, RelayOnly bool
	Servers                      []ice.Server
}

func DecodeRTCOptions(b []byte) (RTCOptions, error) {
	var v RTCOptions
	if len(b) > 24<<10 || json.Unmarshal(b, &v) != nil || len(v.Ufrag) > 256 || len(v.Pwd) > 256 || len(v.Servers) > 32 {
		return v, ErrBad
	}
	n := 0
	for _, s := range v.Servers {
		n += len(s.URLs)
		if n > 32 || len(s.Username) > 512 || len(s.Credential) > 512 {
			return v, ErrBad
		}
		for _, u := range s.URLs {
			if len(u) > 512 {
				return v, ErrBad
			}
		}
	}
	return v, nil
}

type RTCPollResult struct {
	Events  []ice.Event
	Packets [][]byte
}

type RTCStatsResult struct {
	Stats ice.Stats
	More  bool
}
