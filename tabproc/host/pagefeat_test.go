package host

import (
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type featureSpell struct {
	checked atomic.Int32
	block   <-chan struct{}
}

func (s *featureSpell) Generation() uint64 { return 1 }
func (s *featureSpell) Misspelled(text, lang string) [][2]int {
	s.checked.Add(1)
	if s.block != nil {
		<-s.block
	}
	if i := strings.Index(text, "teh"); i >= 0 {
		return [][2]int{{i, i + 3}}
	}
	return nil
}
func (s *featureSpell) Suggest(word, lang string, n int) []string {
	if word == "teh" && n > 0 {
		return []string{"the"}
	}
	return nil
}
func TestFeatureSpellWorker(t *testing.T) {
	release := make(chan struct{})
	checker := &featureSpell{block: release}
	tab := &Tab{o: Options{Spell: checker}}
	a, b := net.Pipe()
	server := wire.NewMux(wire.NewStreamConn(a), func(m wire.Msg, r wire.Responder) {
		if m.Kind == proto.KSpell {
			tab.spellCall(m, r)
		} else {
			r.Reply(m.Kind, nil)
		}
	}, wire.MuxOptions{Workers: 1})
	defer server.Close()
	client := wire.NewMux(wire.NewStreamConn(b), nil, wire.MuxOptions{})
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan proto.SpellResult, 1)
	go func() {
		m, _ := client.Call(ctx, proto.KSpell, proto.EncodeFeature(proto.SpellQuery{Op: 1, Text: "teh cat", Lang: "en"}))
		var r proto.SpellResult
		proto.DecodeFeature(m.Payload, &r)
		done <- r
	}()
	deadline := time.Now().Add(time.Second)
	for checker.checked.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err := client.Call(ctx, proto.KLifecycle, nil); err != nil {
		close(release)
		t.Fatal("spelling blocked mux", err)
	}
	close(release)
	select {
	case r := <-done:
		if len(r.Ranges) != 1 || r.Ranges[0] != [2]int{0, 3} {
			t.Fatal(r)
		}
	case <-ctx.Done():
		t.Fatal("missing result")
	}
	for _, q := range []proto.SpellQuery{{Op: 4}, {Op: 1, Text: strings.Repeat("x", 16001)}, {Op: 2, Max: 17}, {Op: 1, Lang: strings.Repeat("e", 36)}} {
		if _, err := client.Call(ctx, proto.KSpell, proto.EncodeFeature(q)); err == nil {
			t.Fatal("invalid query accepted", q.Op)
		}
	}
}
