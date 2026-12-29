package host

// Positions for a tab's page (docs/tab-isolation.md, "Permissions in
// tab processes"): the browser reads the system's location provider and
// sends positions only while the committed top-level document is
// allowed (its origin stored in the profile, or a grant for that very
// document), coarsened here for an approximate grant, never by the tab.

import (
	"errors"
	"math"
	"time"

	"browser/platform/location"
	"browser/tabproc/broker"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

const (
	// maxLocationStreams bounds a tab's position streams (the engine
	// shares one per document).
	maxLocationStreams = 4
	// locationWriteTimeout: a tab that stops reading its positions for
	// this long is ended (it would hold the system's provider).
	locationWriteTimeout = 5 * time.Second
)

// Stream errors (tab/location.go maps them to the API's codes).
var (
	errLocationDenied      = errors.New(proto.LocationDenied)
	errLocationUnavailable = errors.New(proto.LocationUnavailable)
)

// locationAllowed reports whether document doc (the committed top-level
// one, of origin) may get positions now, and how precise.
func (t *Tab) locationAllowed(doc broker.DocID, origin string) (precise, ok bool) {
	if t.o.LocationDecision == nil {
		return false, false
	}
	if top, ok := t.topSite(); !ok || top.ID != doc || top.Origin != origin {
		return false, false // not the committed document any more
	}
	switch d, precise := t.o.LocationDecision(origin); d {
	case proto.DecisionAllow:
		return precise, true
	case proto.DecisionAsk:
		t.perm.mu.Lock()
		g := t.perm.locGrant
		t.perm.mu.Unlock()
		if g.ok && g.doc == doc {
			return g.precise, true // granted for this document
		}
	}
	return false, false
}

// permChanges returns a channel closed when stored decisions or the
// committed document change.
func (t *Tab) permChanges() <-chan struct{} {
	t.perm.mu.Lock()
	defer t.perm.mu.Unlock()
	if t.perm.changed == nil {
		t.perm.changed = make(chan struct{})
	}
	return t.perm.changed
}

// permChangedLocked wakes permChanges waiters (perm.mu held).
func (t *Tab) permChangedLocked() {
	if t.perm.changed != nil {
		close(t.perm.changed)
		t.perm.changed = nil
	}
}

func locFix(f location.Fix) proto.LocationFix {
	opt := func(v *float64) float64 {
		if v == nil {
			return math.NaN()
		}
		return *v
	}
	return proto.LocationFix{Latitude: f.Latitude, Longitude: f.Longitude, Accuracy: f.Accuracy,
		Altitude: opt(f.Altitude), AltitudeAccuracy: opt(f.AltitudeAccuracy), Heading: opt(f.Heading), Speed: opt(f.Speed), Timestamp: f.Timestamp}
}

type report struct {
	f    location.Fix
	code int
}

// location answers a KLocation with a stream of positions. Refusals are
// errors (they need no stream credit from the tab), and never block the
// connection's worker.
func (t *Tab) location(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeLocationStart(m.Payload)
	if err == nil && m.ID == 0 {
		err = errors.New("host: location without a call")
	}
	if err != nil {
		t.fail(err)
		return
	}
	top, ok := t.topSite()
	if !ok {
		r.Error(proto.LocationDenied)
		return
	}
	precise, ok := t.locationAllowed(top.ID, top.Origin)
	if !ok {
		r.Error(proto.LocationDenied)
		return
	}
	if t.o.Location == nil {
		r.Error(proto.LocationUnavailable)
		return
	}
	select {
	case t.perm.streams <- struct{}{}:
	default:
		r.Error(proto.LocationUnavailable)
		return
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		<-t.perm.streams
		r.Error(proto.LocationUnavailable)
		return
	}
	go t.locationStream(s, r, top, precise, q.High)
}

func (t *Tab) locationStream(s wire.StreamWriter, r wire.Responder, top broker.Doc, precise, high bool) {
	defer func() { <-t.perm.streams }()
	latest := make(chan report, 1)
	stop := t.o.Location.StartLocation(precise, precise && high, func(f location.Fix, code int) {
		// Never blocks the provider: only the latest report waits.
		for {
			select {
			case latest <- report{f, code}:
				return
			default:
			}
			select {
			case <-latest:
			default:
			}
		}
	})
	if stop == nil {
		s.Close(errLocationUnavailable)
		return
	}
	stopped := false
	halt := func() {
		if !stopped {
			stopped = true
			stop()
		}
	}
	defer halt()
	// One write at a time, on its own goroutine: a tab withholding
	// credit cannot hold this loop, and is ended if it stays stuck.
	var writing chan error
	var deadline <-chan time.Time
	finish := func(err error) {
		halt() // the provider stops at once, whatever the tab does
		if writing != nil {
			select {
			case <-writing:
			case <-time.After(locationWriteTimeout):
				t.fail(errors.New("host: tab stopped reading positions"))
				return
			case <-t.proc.Done():
				return
			}
		}
		s.Close(err)
	}
	for {
		// Subscribe, then check: a change between the admission (or
		// the last check) and this wait is never missed.
		changes := t.permChanges()
		if p, ok := t.locationAllowed(top.ID, top.Origin); !ok || p != precise {
			finish(errLocationDenied)
			return
		}
		var rep report
		select {
		case rep = <-latest:
		case err := <-writing:
			writing, deadline = nil, nil
			if err != nil {
				s.Close(nil)
				return
			}
			continue
		case <-deadline:
			halt()
			t.fail(errors.New("host: tab stopped reading positions"))
			return
		case <-changes:
			// A new document or a decision changed in Settings: the
			// loop checks again, and stops at once if no longer allowed.
			continue
		case <-r.Canceled():
			finish(nil)
			return
		case <-t.proc.Done():
			return
		}
		if p, ok := t.locationAllowed(top.ID, top.Origin); !ok || p != precise {
			finish(errLocationDenied)
			return
		}
		if rep.code != 0 || !rep.f.Valid() {
			if rep.code == 1 {
				finish(errLocationDenied) // denied by the system
			} else {
				finish(errLocationUnavailable)
			}
			return
		}
		if t.hidden.Load() || writing != nil {
			continue // a hidden tab gets no positions; a stuck one no more
		}
		f := rep.f
		if !precise {
			var ok bool
			if t.o.Coarsen == nil {
				finish(errLocationUnavailable)
				return
			}
			if f, ok = t.o.Coarsen(top.Origin, f); !ok {
				finish(errLocationUnavailable)
				return
			}
		}
		b := locFix(f).Encode()
		w := make(chan error, 1)
		writing, deadline = w, time.After(locationWriteTimeout)
		go func() {
			_, err := s.Write(b)
			w <- err
		}()
	}
}
