package pc

import (
	"browser/rtc/ice"
	"testing"
)

type serverErrorAgent struct {
	ICEAgent
	events []ice.Event
}

func (a *serverErrorAgent) Events() []ice.Event { return a.events }

type serverErrorObserver struct {
	Observer
	url, text string
	code      int
}

func (o *serverErrorObserver) OnICECandidateError(_ string, _ int, url string, code int, text string) {
	o.url, o.code, o.text = url, code, text
}

func TestTURNResolutionErrorObserver(t *testing.T) {
	o := &serverErrorObserver{}
	p := &PeerConnection{env: &Env{}, observer: o}
	a := &serverErrorAgent{events: []ice.Event{{Kind: ice.EventServerError, URL: "turns:turn.example", Message: "ICE server name resolution failed"}}}
	st := &secureTransport{p: p, agent: a}
	st.handleEvents()
	if o.url != "turns:turn.example" || o.code != 701 || o.text == "" {
		t.Fatalf("ICE error callback = %+v", o)
	}
}
