package broker

import (
	"errors"
	"net/url"
	"testing"

	"browser/netload"
)

// A proceed is let through only for the newest top-level navigation's
// failure, of that kind and URL, once.
func TestTakeFailure(t *testing.T) {
	n := &Net{navChanged: make(chan struct{})}
	hu, _ := url.Parse("http://plain.example/")
	n.navGen = 3
	n.noteFailure(3, hu, nil, true, &netload.HTTPSOnlyError{URL: hu, Err: errors.New("x")})
	if _, ok := n.PeekFailure(FailBlocked, hu); ok {
		t.Fatal("wrong kind matched")
	}
	other, _ := url.Parse("http://other.example/")
	if _, ok := n.PeekFailure(FailHTTPSOnly, other); ok {
		t.Fatal("wrong URL matched")
	}
	if f := n.LastFailure(); f.Req == nil || f.Req.String() != hu.String() {
		t.Fatal("no failure record")
	}
	f, ok := n.PeekFailure(FailHTTPSOnly, hu)
	if !ok || !f.Browser {
		t.Fatal("no failure to proceed from")
	}
	target, from, ok := n.TakeFailure(f)
	if !ok || target.String() != hu.String() || from != nil {
		t.Fatal("failure not taken", target, from, ok)
	}
	if _, _, ok := n.TakeFailure(f); ok {
		t.Fatal("taken twice")
	}
	if _, ok := n.PeekFailure(FailHTTPSOnly, hu); ok {
		t.Fatal("used record matched")
	}
	// the error page stays recorded for the address bar
	if f := n.LastFailure(); f.Req == nil {
		t.Fatal("error page record lost")
	}
	// a newer navigation voids it; a late failure of an older one is ignored
	n.noteFailure(3, hu, nil, true, &netload.HTTPSOnlyError{URL: hu, Err: errors.New("x")})
	f, _ = n.PeekFailure(FailHTTPSOnly, hu)
	n.navGen = 4
	if _, _, ok := n.TakeFailure(f); ok {
		t.Fatal("taken after a newer navigation")
	}
	if f := n.LastFailure(); f.Req != nil {
		t.Fatal("stale failure shown")
	}
	n.noteFailure(3, hu, nil, true, &netload.HTTPSOnlyError{URL: hu, Err: errors.New("x")})
	if f := n.LastFailure(); f.Req != nil {
		t.Fatal("an older navigation's failure was recorded")
	}
}
