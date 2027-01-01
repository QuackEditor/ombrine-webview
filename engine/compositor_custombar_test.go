package engine

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"

	"browser/platform"
)

// A viewport with a ::-webkit-scrollbar bar scrolls on the compositor,
// and its frames match the loop's (the thumb moved, the track kept).
func TestCompositorCustomScrollbar(t *testing.T) {
	styles := map[string]string{
		// nerfcheck.com: transparent track, bordered round thumb
		"thumb": `::-webkit-scrollbar{width:10px;height:10px}::-webkit-scrollbar-track{background:transparent}::-webkit-scrollbar-thumb{background:#232328;border:3px solid #08080a;border-radius:999px}`,
		// an opaque bar, a track with margins, a translucent thumb
		"track": `::-webkit-scrollbar{width:14px;background:rgb(30,30,30)}::-webkit-scrollbar-track{background:rgb(60,90,60);margin:20px 0}::-webkit-scrollbar-thumb{background:rgba(250,250,250,.6);border-radius:4px;min-height:40px}`,
		// no thumb style: nothing moves
		"nothumb": `::-webkit-scrollbar{width:12px;background:rgb(200,0,0)}`,
	}
	for _, dpr := range []float64{1, 1.5, 2} {
		for name, style := range styles {
			t.Run(fmt.Sprintf("%s-dpr%g", name, dpr), func(t *testing.T) {
				withScrollbarSize(t, 15)
				fl := &frameLog{keep: true}
				tp := newCompPage(t, stripesPage(`<style>`+style+`</style>`, ``), fl, func(c *Config) { c.DPR = dpr })
				waitBands(t, tp, 0, int(1100*dpr))
				cp := &tp.Page.comp
				cp.mu.Lock()
				custom := cp.c.bar.custom != nil
				cp.mu.Unlock()
				if !custom {
					t.Fatal("the commit does not model the custom scrollbar")
				}
				busy(t, tp, busyPeriod)
				t0 := time.Now()
				tp.SendInput(platform.WheelEvent{X: probeX, Y: probeY + 200, DY: 300})
				deadline := time.Now().Add(busyFrameLimit())
				for compStatsOf(tp).frames == 0 && time.Now().Before(deadline) {
					time.Sleep(2 * time.Millisecond)
				}
				if st := compStatsOf(tp); st.fast != 1 || st.frames == 0 {
					t.Fatalf("not scrolled by the compositor: %+v", st)
				}
				time.Sleep(10 * time.Millisecond)
				fl.mu.Lock()
				f := fl.frames[len(fl.frames)-1]
				fl.mu.Unlock()
				if !f.at.After(t0) {
					t.Fatal("no frame after the wheel")
				}
				tp.idle()
				img, err := tp.Snapshot(false)
				if err != nil {
					t.Fatal(err)
				}
				// (at a fractional ratio the thumb moves by whole device
				// pixels: its edges may differ, within the bar)
				w := img.Rect.Dx()
				barX := w - int(math.Ceil(15*dpr))
				inBar, outBar := 0, 0
				var first image.Point
				for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
					for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
						p, q := f.img.RGBAAt(x, y), img.RGBAAt(x, y)
						if absd(p.R, q.R) > 2 || absd(p.G, q.G) > 2 || absd(p.B, q.B) > 2 || absd(p.A, q.A) > 2 {
							if x >= barX && dpr != math.Trunc(dpr) {
								inBar++
								continue
							}
							if outBar == 0 {
								first = image.Pt(x, y)
							}
							outBar++
						}
					}
				}
				if outBar > 0 || inBar > 4*(w-barX) {
					t.Errorf("compositor frame differs from the loop's frame in %d pixels outside the bar (first at %v: %v vs %v), %d in it",
						outBar, first, f.img.RGBAAt(first.X, first.Y), img.RGBAAt(first.X, first.Y), inBar)
				}
			})
		}
	}
}
