package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"browser/platform"
	"browser/profile"
)

func TestTouchScrollSteps(t *testing.T) {
	for _, scale := range []float64{1, 2, 2.625} {
		s := touchScrollSteps{step: 48 * scale}
		for i, in := range []struct{ dx, dy, x, y float64 }{
			{10, 20, 0, 0}, {10, 20, 0, 0}, {30, 20, 48, 48},
			{0, 100, 0, 96}, {0, -80, 0, -48},
		} {
			x, y := s.add(in.dx*scale, in.dy*scale)
			if x != in.x*scale || y != in.y*scale {
				t.Fatalf("scale %g step %d: %g,%g", scale, i, x, y)
			}
		}
		// Fling starts with the drag's remaining movement.
		fling := s
		if _, y := fling.add(0, -34*scale); y != -48*scale {
			t.Fatalf("scale %g: lost drag remainder: %g", scale, y)
		}
	}
	s := touchScrollSteps{}
	if x, y := s.add(1.25, -2.5); x != 1.25 || y != -2.5 {
		t.Fatal("default changed continuous scrolling")
	}
}

func TestSteppedTouchScrollFling(t *testing.T) {
	h, _ := startTouchUI(t, `<!doctype html><meta name=viewport content="width=device-width"><title>ready</title>
<body style="margin:0;height:10000px"><script>
var bad=0;
addEventListener('scroll',()=>{
 if(Math.abs(scrollY/48-Math.round(scrollY/48))>0.001) bad++;
 document.title='y'+Math.round(scrollY)+':'+bad;
});</script>`)
	if err := h.b.prof.Prefs().Update(func(p *profile.Prefs) { p.SteppedTouchScroll = true }); err != nil {
		t.Fatal(err)
	}
	x, y := h.pagePt(500, 450)
	h.touch(platform.TouchStart, 0, 0, gp(0, x, y))
	for i := 1; i <= 6; i++ {
		h.touch(platform.TouchMove, int64(i*10), -1, gp(0, x, y-float64(i*30)))
	}
	h.touch(platform.TouchEnd, 65, 0, gp(0, x, y-195))
	waitUntil(t, "stepped fling beyond finger movement", func() bool {
		_, ti, _ := h.shown()
		var offset, bad int
		fmt.Sscanf(ti, "y%d:%d", &offset, &bad)
		if bad != 0 {
			t.Fatalf("fling emitted a partial step: %s", ti)
		}
		return offset > 600
	})
}

func TestSteppedTouchScrollPrevented(t *testing.T) {
	h, _ := startTouchUI(t, touchTestPage)
	if err := h.b.prof.Prefs().Update(func(p *profile.Prefs) { p.SteppedTouchScroll = true }); err != nil {
		t.Fatal(err)
	}
	x, y := h.pagePt(100, 150)
	h.touch(platform.TouchStart, 0, 0, gp(0, x, y))
	for i := 1; i <= 8; i++ {
		h.touch(platform.TouchMove, int64(i*16), -1, gp(0, x, y-float64(i*15)))
	}
	h.touch(platform.TouchEnd, 300, 0, gp(0, x, y-120))
	time.Sleep(300 * time.Millisecond)
	h.eval(`document.title="top"+box.scrollTop+","+Math.round(scrollY)`)
	waitTitleHas(h, "top0,0")
}

func TestSteppedTouchScrollUI(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			h, _ := startTouchUI(t, touchTestPage)
			if err := h.b.prof.Prefs().Update(func(p *profile.Prefs) { p.SteppedTouchScroll = enabled }); err != nil {
				t.Fatal(err)
			}
			x, y := h.pagePt(500, 400)
			h.touch(platform.TouchStart, 0, 0, gp(0, x, y))
			for i := 1; i <= 10; i++ {
				h.touch(platform.TouchMove, int64(i*16), -1, gp(0, x, y-float64(i*21)))
			}
			h.touch(platform.TouchEnd, 400, 0, gp(0, x, y-210))
			want := "y202" // all but the slop
			if enabled {
				want = "y192"
			}
			waitTitleHas(h, want)
			if enabled {
				// A second swipe does not inherit the previous ten-pixel remainder.
				h.touch(platform.TouchStart, 500, 0, gp(0, x, y))
				h.touch(platform.TouchMove, 516, -1, gp(0, x, y-48))
				h.touch(platform.TouchEnd, 800, 0, gp(0, x, y-48))
				time.Sleep(100 * time.Millisecond)
				_, ti, _ := h.shown()
				if ti != want {
					t.Fatalf("new swipe inherited remainder: %s", ti)
				}
			}
			// Turning the option off applies to the next gesture without restart.
			if err := h.b.prof.Prefs().Update(func(p *profile.Prefs) { p.SteppedTouchScroll = false }); err != nil {
				t.Fatal(err)
			}
			h.touch(platform.TouchStart, 900, 0, gp(0, x, y))
			h.touch(platform.TouchMove, 916, -1, gp(0, x, y-20))
			h.touch(platform.TouchEnd, 1200, 0, gp(0, x, y-20))
			if enabled {
				want = "y204"
			} else {
				want = "y214"
			}
			ti := waitTitleHas(h, want)
			if strings.Contains(ti, "wheel") || strings.Contains(ti, "click") {
				t.Fatalf("touch became wheel or click: %s", ti)
			}
		})
	}
}
