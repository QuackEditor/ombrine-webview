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

// code maps the browser's answer to the API's error codes: 1 denied,
// else 2 unavailable.
func code(err error) int {
	if err != nil && err.Error() == proto.LocationDenied {
		return 1
	}
	return 2
}

// StartLocation streams positions from the browser until stopped; an
// error (denied, unavailable, a lost stream) ends it.
func (l remoteLocation) StartLocation(precise, high bool, report func(location.Fix, int)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stop := func() { once.Do(cancel) }
	go func() {
		defer stop()
		// CallStream closes body when ctx ends.
		_, body, err := l.t.mux.CallStream(ctx, proto.KLocation, proto.LocationStart{High: high}.Encode())
		if err == nil && body == nil {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			if ctx.Err() == nil {
				report(location.Fix{}, code(err))
			}
			return
		}
		b := make([]byte, proto.LocationFixSize)
		for {
			if _, err := io.ReadFull(body, b); err != nil {
				if ctx.Err() == nil {
					report(location.Fix{}, code(err))
				}
				return
			}
			f, err := proto.DecodeLocationFix(b)
			if err != nil {
				report(location.Fix{}, 2)
				return
			}
			report(location.Fix{Latitude: f.Latitude, Longitude: f.Longitude, Accuracy: f.Accuracy,
				Altitude: optional(f.Altitude), AltitudeAccuracy: optional(f.AltitudeAccuracy),
				Heading: optional(f.Heading), Speed: optional(f.Speed), Timestamp: f.Timestamp}, 0)
		}
	}()
	return stop
}
