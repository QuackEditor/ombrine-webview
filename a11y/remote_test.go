package a11y

import (
	"browser/internal/geom"
	"testing"
)

func TestRemoteBoundsClipping(t *testing.T) {
	m := NewHub().NewTree()
	m.SetBoundsClipping(true)
	m.Apply(&Update{Scale: 2, ScrollX: 50, ScrollY: 100})
	m.SetOrigin(10, 80, geom.RectXYWH(10, 80, 200, 120))
	r := m.ToWindow(geom.RectXYWH(-500, -500, 2000, 2000))
	if r != geom.RectXYWH(10, 80, 200, 120) {
		t.Fatal(r)
	}
	// The browser shrinks the viewport without receiving a child update.
	m.SetOrigin(10, 80, geom.RectXYWH(10, 80, 100, 60))
	r = m.ToWindow(geom.RectXYWH(-500, -500, 2000, 2000))
	if r != geom.RectXYWH(10, 80, 100, 60) {
		t.Fatal(r)
	}
	m.SetOrigin(10, 80, geom.Rect{})
	if r := m.ToWindow(geom.RectXYWH(0, 0, 500, 500)); r != (geom.Rect{}) {
		t.Fatal("empty browser clip exposed content", r)
	}
}
func TestUpdateObserver(t *testing.T) {
	m := NewHub().NewTree()
	called := 0
	m.SetUpdateObserver(func(u *Update) {
		called++
		if m.Doc().Root != u.Root {
			t.Fatal("observer before publish")
		}
	})
	m.Apply(&Update{Reset: true, Root: 5})
	m.SetUpdateObserver(nil)
	m.Apply(&Update{})
	if called != 1 {
		t.Fatal(called)
	}
}
