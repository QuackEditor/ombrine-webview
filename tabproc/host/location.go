package host

// Positions for a tab's page (docs/tab-isolation.md, "Permissions in
// tab processes"): the browser reads the system's location provider and
// sends positions only while the committed top-level origin is allowed
// (stored in the profile, or granted for this document), coarsened here
// for an approximate grant, never by the tab.

import (
	"math"

	"browser/platform/location"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

// maxLocationStreams bounds a tab's position streams (the engine shares
// one per document).
const maxLocationStreams = 4

// locationAllowed reports whether the committed site may get positions
// now, and how precise.
func (t *Tab) locationAllowed(origin string, gen uint64) (precise, ok bool) {
	t.perm.mu.Lock()
	g := t.perm.locGrant
	t.perm.mu.Unlock()
	if t.o.LocationDecision == nil {
		return false, false
	}
	switch d, precise := t.o.LocationDecision(origin); d {
	case proto.DecisionAllow:
		return precise, true
	case proto.DecisionAsk:
		if g.ok && g.gen == gen {
			return g.precise, true // granted for this document
		}
	}
	return false, false
}

func (t *Tab) permGen() (uint64, <-chan struct{}) {
	t.perm.mu.Lock()
	defer t.perm.mu.Unlock()
	if t.perm.cancel == nil {
		t.perm.cancel = make(chan struct{})
	}
	return t.perm.gen, t.perm.cancel
}

func locFix(f location.Fix, code int) proto.LocationFix {
	opt := func(v *float64) float64 {
		if v == nil {
			return math.NaN()
		}
		return *v
	}
	return proto.LocationFix{Code: uint8(code), Latitude: f.Latitude, Longitude: f.Longitude, Accuracy: f.Accuracy,
		Altitude: opt(f.Altitude), AltitudeAccuracy: opt(f.AltitudeAccuracy), Heading: opt(f.Heading), Speed: opt(f.Speed), Timestamp: f.Timestamp}
}

type report struct {
	f    location.Fix
	code int
}

// location answers a KLocation with a stream of positions.
func (t *Tab) location(m wire.Msg, r wire.Responder) {
	q, err := proto.DecodeLocationStart(m.Payload)
	if err != nil || m.ID == 0 {
		t.fail(err)
		return
	}
	s := r.Stream()
	if wire.StreamErr(s) != nil {
		r.Error("too many requests at once")
		return
	}
	end := func(code int) {
		s.Write(locFix(location.Fix{}, code).Encode())
		s.Close(nil)
	}
	top, gen0, ok := t.currentSite()
	gen, gone := t.permGen()
	if !ok || gen != gen0 || t.o.Location == nil {
		end(1)
		return
	}
	precise, ok := t.locationAllowed(top.Origin, gen)
	if !ok {
		end(1)
		return
	}
	select {
	case t.perm.streams <- struct{}{}:
	default:
		end(2)
		return
	}
	go func() {
		defer func() { <-t.perm.streams }()
		latest := make(chan report, 1)
		stop := t.o.Location.StartLocation(precise, precise && q.High, func(f location.Fix, code int) {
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
			end(2)
			return
		}
		defer stop()
		for {
			var rep report
			select {
			case rep = <-latest:
			case <-r.Canceled():
				s.Close(nil)
				return
			case <-gone: // another top-level document
				end(1)
				return
			case <-t.proc.Done():
				return
			}
			// Revoked meanwhile (Settings, a blocked site)?
			if p, ok := t.locationAllowed(top.Origin, gen); !ok || p != precise {
				end(1)
				return
			}
			if rep.code != 0 || !rep.f.Valid() {
				code := 2 // unavailable
				if rep.code == 1 {
					code = 1 // denied by the system
				}
				end(code)
				return
			}
			if t.hidden.Load() {
				continue // a hidden tab gets no positions
			}
			f := rep.f
			if !precise {
				if t.o.Coarsen == nil {
					end(2)
					return
				}
				if f, ok = t.o.Coarsen(top.Origin, f); !ok {
					end(2)
					return
				}
			}
			if _, err := s.Write(locFix(f, 0).Encode()); err != nil {
				s.Close(err)
				return
			}
		}
	}()
}
