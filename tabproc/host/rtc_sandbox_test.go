//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"

	"browser/engine"
	_ "browser/media/all"
	"browser/netload"
	"browser/platform/headless"
	"browser/profile"
	"browser/rtc"
	"browser/rtc/pc"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// Real sockets are restricted to localhost even for ICE interface discovery.
type rtcLoopbackNet struct{ rtc.Net }

func (rtcLoopbackNet) Interfaces() ([]rtc.Interface, error) {
	return []rtc.Interface{{Name: "loopback", Default: true, Kind: rtc.NetLoopback, Addrs: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}}}, nil
}

func TestTabRTCPeerPair(t *testing.T) {
	skipUnavailable(t)
	engine.SetRTCNet(rtcLoopbackNet{pc.SystemNet()})
	defer engine.SetRTCNet(nil)
	var mu sync.Mutex
	pending := [2][]json.RawMessage{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := 0
		if r.URL.Query().Get("role") == "1" {
			role = 1
		}
		if r.URL.Path == "/signal" {
			if r.Method == "POST" {
				b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				pending[1-role] = append(pending[1-role], b)
				mu.Unlock()
				w.Write([]byte("ok"))
				return
			}
			mu.Lock()
			q := pending[role]
			pending[role] = nil
			mu.Unlock()
			if q == nil {
				q = []json.RawMessage{}
			}
			json.NewEncoder(w).Encode(q)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>starting</title><script>
var role=%d,p,dc,audio=false,video=false,message=false,ap=false,vp=false;
function status(){document.title=audio&&video&&message&&ap&&vp?'rtc passed':'rtc waiting '+audio+' '+video+' '+message+' '+ap+' '+vp;}
function channel(c){dc=c;c.onmessage=e=>{if(e.data==='hello'){message=true;c.send('reply');status();}else if(e.data==='reply'){message=true;status();}};c.onopen=()=>{if(role===0)c.send('hello');};}
function gathered(){return new Promise(resolve=>{if(p.iceGatheringState==='complete'){resolve();return;}p.onicegatheringstatechange=()=>{if(p.iceGatheringState==='complete')resolve();};});}
async function send(){await gathered();await fetch('/signal?role='+role,{method:'POST',body:JSON.stringify({type:p.localDescription.type,sdp:p.localDescription.sdp})});}
async function boot(){
 p=new RTCPeerConnection();p.ontrack=e=>{if(e.track.kind==='audio')audio=true;else {video=true;const v=document.createElement('video');v.muted=true;v.autoplay=true;v.srcObject=new MediaStream([e.track]);document.body.appendChild(v);v.play().catch(()=>{});}status();};p.ondatachannel=e=>channel(e.channel);
 const s=await navigator.mediaDevices.getUserMedia({audio:true,video:{width:160,height:120,frameRate:10}});for(const tr of s.getTracks())p.addTrack(tr,s);
 if(role===0){channel(p.createDataChannel('test'));await p.setLocalDescription(await p.createOffer());await send();}
 async function poll(){try{const q=await (await fetch('/signal?role='+role)).json();for(const d of q){await p.setRemoteDescription(d);if(d.type==='offer'){await p.setLocalDescription(await p.createAnswer());await send();}}setTimeout(poll,30);}catch(e){document.title='rtc error '+e.name+' '+e.message;}}
 poll();
 async function mediaStats(){try{const stats=await p.getStats();stats.forEach(s=>{if(s.type==='inbound-rtp'&&s.packetsReceived>0){if(s.kind==='audio')ap=true;if(s.kind==='video'&&s.framesDecoded>0)vp=true;}});status();if(document.title!=='rtc passed')setTimeout(mediaStats,300);}catch(e){document.title='stats error '+e.message;}}
 mediaStats();
}
boot().catch(e=>{document.title='rtc error '+e.name+' '+e.message;});
</script>`, role)
	}))
	defer srv.Close()
	prof := profile.OpenInMemory()
	defer prof.Close()
	if err := engine.SetMediaPermission(prof.Prefs(), srv.URL, engine.PermissionCamera, profile.ToggleAllow); err != nil {
		t.Fatal(err)
	}
	var firstRTCWatcher *watcher
	for i := 0; i < 2; i++ {
		capture, err := headless.NewCaptureSet(headless.CaptureOptions{})
		if err != nil {
			t.Fatal(err)
		}
		w := newWatcher()
		tab, err := Start(Options{W: 160, H: 120, Scripting: true, Profile: prof, Loader: prof.NewLoader(), Capture: capture, OnFrame: w.onFrame, OnState: w.onState, CaptureDecision: func(string) (uint8, uint8) { return proto.DecisionAllow, proto.DecisionAllow }, PermState: func(string) proto.PermState {
			return proto.PermState{Camera: proto.DecisionAllow, Microphone: proto.DecisionAllow}
		}})
		if err != nil {
			t.Fatal(err)
		}
		defer tab.Close()
		if err = tab.Navigate(fmt.Sprintf("%s/?role=%d", srv.URL, i)); err != nil {
			t.Fatal(err)
		}
		// Wait after both children exist.
		if i == 0 {
			firstRTCWatcher = w
		} else {
			w.until(t, "RTC answerer", func(s proto.State, _ *image.RGBA) bool { return s.Title == "rtc passed" })
			firstRTCWatcher.until(t, "RTC offerer", func(s proto.State, _ *image.RGBA) bool { return s.Title == "rtc passed" })
		}
	}
}

// A compromised child can name only its current documents and its own
// agent handles. A payload cannot supply a UDP destination to Send.
func TestTabRTCRefusals(t *testing.T) {
	skipUnavailable(t)
	engine.SetRTCNet(rtcLoopbackNet{pc.SystemNet()})
	defer engine.SetRTCNet(nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>ready</title>") }))
	defer srv.Close()
	// A browser-owned grant makes ordinary host candidates observable even
	// though this loopback-only test network has no mDNS responder.
	prof := profile.OpenInMemory()
	defer prof.Close()
	if err := engine.SetMediaPermission(prof.PermissionPrefs(), srv.URL, engine.PermissionCamera, profile.ToggleAllow); err != nil {
		t.Fatal(err)
	}
	watcher := newWatcher()
	tab, err := Start(Options{Profile: prof, W: 160, H: 120, Scripting: true, Loader: netload.NewLoader(), OnFrame: watcher.onFrame, OnState: watcher.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err = tab.Navigate(srv.URL); err != nil {
		t.Fatal(err)
	}
	watcher.until(t, "RTC document", func(s proto.State, _ *image.RGBA) bool { return s.Title == "ready" })
	doc, _ := tab.net.Docs.Top()
	call := func(q proto.RTCRequest) ([]byte, bool) {
		t.Helper()
		r := &rtcTestResponse{answer: make(chan rtcTestAnswer, 1)}
		tab.rtcRequest(wire.Msg{ID: 1, Kind: proto.KRTC, Payload: q.Encode()}, r)
		select {
		case a := <-r.answer:
			return a.data, a.failed
		case <-time.After(5 * time.Second):
			t.Fatal("RTC handler blocked")
			return nil, true
		}
	}
	options, _ := json.Marshal(proto.RTCOptions{Ufrag: "abcd", Pwd: "abcdefghijklmnopqrstuv"})
	q := proto.RTCRequest{Doc: uint64(doc.ID), Op: proto.RTCOpen, Data: options}
	if _, failed := call(proto.RTCRequest{Doc: 1 << 63, Op: proto.RTCOpen, Data: options}); !failed {
		t.Fatal("foreign document")
	}
	b, failed := call(q)
	if failed || len(b) != 8 {
		t.Fatal("open refused")
	}
	handle := binary.LittleEndian.Uint64(b)
	// The opening relay policy remains a floor after RTCConfig and gathering.
	relayOptions, _ := json.Marshal(proto.RTCOptions{Ufrag: "abcd", Pwd: "abcdefghijklmnopqrstuv", RelayOnly: true})
	rb, refused := call(proto.RTCRequest{Doc: q.Doc, Op: proto.RTCOpen, Data: relayOptions})
	if refused || len(rb) != 8 {
		t.Fatal("relay open refused")
	}
	rh := binary.LittleEndian.Uint64(rb)
	if _, failed := call(proto.RTCRequest{Doc: q.Doc, Handle: rh, Op: proto.RTCConfig, Data: options}); failed {
		t.Fatal("relay configuration refused")
	}
	if _, failed := call(proto.RTCRequest{Doc: q.Doc, Handle: rh, Op: proto.RTCGather}); failed {
		t.Fatal("relay gather refused")
	}
	sb, refused := call(proto.RTCRequest{Doc: q.Doc, Handle: rh, Op: proto.RTCStats, Data: []byte{0}})
	var stats proto.RTCStatsResult
	if refused || json.Unmarshal(sb, &stats) != nil || len(stats.Stats.Local) != 0 {
		t.Fatal("RTCConfig cleared opening relay policy")
	}
	if _, failed := call(proto.RTCRequest{Doc: q.Doc, Handle: rh, Op: proto.RTCClose}); failed {
		t.Fatal("relay close refused")
	}
	// Positive control: this environment can publish ordinary host candidates.
	if _, failed := call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCGather}); failed {
		t.Fatal("ordinary gather refused")
	}
	sb, refused = call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCStats, Data: []byte{0}})
	if refused || json.Unmarshal(sb, &stats) != nil || len(stats.Stats.Local) == 0 {
		t.Fatal("ordinary gather did not publish host candidates")
	}

	if _, failed = call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCSend, Data: []byte("127.0.0.1:53 arbitrary packet")}); !failed {
		t.Fatal("unselected UDP send")
	}
	if _, failed = call(proto.RTCRequest{Doc: q.Doc, Handle: handle + 1, Op: proto.RTCSend, Data: []byte("packet")}); !failed {
		t.Fatal("unknown handle")
	}
	if _, failed = call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCCandidate, Data: []byte("candidate:1 1 udp 100 169.254.169.254 3478 typ host")}); !failed {
		t.Fatal("metadata candidate")
	}
	// Ordinary SDP renegotiation reuses ICE credentials and must not
	// consume the lifetime generation budget. Pace below control admission.
	for i := 0; i < 300; i++ {
		if _, failed = call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCRemote, Data: options}); failed {
			t.Fatalf("same-generation renegotiation %d refused", i)
		}
		if (i+1)%100 == 0 {
			time.Sleep(1100 * time.Millisecond)
		}
	}
	for i := 1; i < proto.RTCMaxAgents; i++ {
		if _, failed = call(q); failed {
			t.Fatalf("agent %d refused", i)
		}
	}
	if _, failed = call(q); !failed {
		t.Fatal("agent limit bypassed")
	}
	tab.net.Docs.Remove(doc.ID)
	if _, failed = call(proto.RTCRequest{Doc: q.Doc, Handle: handle, Op: proto.RTCSend, Data: []byte("packet")}); !failed {
		t.Fatal("revoked handle")
	}
}

type rtcTestAnswer struct {
	data   []byte
	failed bool
}
type rtcTestResponse struct{ answer chan rtcTestAnswer }

func (r *rtcTestResponse) Reply(_ wire.Kind, b []byte) error {
	r.answer <- rtcTestAnswer{data: b}
	return nil
}
func (r *rtcTestResponse) Error(string) error        { r.answer <- rtcTestAnswer{failed: true}; return nil }
func (r *rtcTestResponse) Canceled() <-chan struct{} { return nil }
func (r *rtcTestResponse) Stream() wire.StreamWriter { return nil }
