package tab

// The page's location provider: positions come from the browser
// (host/location.go), which checks the site's permission and coarsens
// approximate grants; the tab never sees the system's provider.

import (
	"context"
	"io"
	"math"
	"sync"

	"browser/platform/location"
	"browser/tabproc/proto"
)

type remoteLocation struct{ t *tab }

func optional(v float64) *float64 {
	if math.IsNaN(v) {
		return nil
	}
	return &v
}

// StartLocation streams positions from the browser until stopped; an
// error (a denied or unavailable report, a lost stream) ends it.
func (l remoteLocation) StartLocation(precise, high bool, report func(location.Fix, int)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stop := func() { once.Do(cancel) }
	go func() {
		defer stop()
		_, body, err := l.t.mux.CallStream(ctx, proto.KLocation, proto.LocationStart{High: high}.Encode())
		if err == nil && body == nil {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			if ctx.Err() == nil {
				report(location.Fix{}, 2)
			}
			return
		}
		go func() { <-ctx.Done(); body.Close() }()
		b := make([]byte, proto.LocationFixSize)
		for {
			if _, err := io.ReadFull(body, b); err != nil {
				if ctx.Err() == nil {
					report(location.Fix{}, 2)
				}
				return
			}
			f, err := proto.DecodeLocationFix(b)
			if err != nil {
				report(location.Fix{}, 2)
				return
			}
			if f.Code != 0 {
				report(location.Fix{}, int(f.Code))
				return
			}
			report(location.Fix{Latitude: f.Latitude, Longitude: f.Longitude, Accuracy: f.Accuracy,
				Altitude: optional(f.Altitude), AltitudeAccuracy: optional(f.AltitudeAccuracy),
				Heading: optional(f.Heading), Speed: optional(f.Speed), Timestamp: f.Timestamp}, 0)
		}
	}()
	return stop
}
