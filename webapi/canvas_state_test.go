package webapi_test

import "testing"

// TestCanvasState checks the bitmap version the engine keeps a canvas's
// pixels by: it changes with drawing and resizing only, is 0 without a
// 2D context, and reading it lets the next drawing request a render.
func TestCanvasState(t *testing.T) {
	e := cvEnv(t)
	n := e.Doc.GetElementByID("c")
	if got := e.W.CanvasState(e.Doc.GetElementByID("d")); got != 0 {
		t.Errorf("canvas without context: state %d, want 0", got)
	}
	s0 := e.W.CanvasState(n)
	if s0 == 0 {
		t.Fatal("2D canvas: state 0")
	}
	e.Run(`ctx.fillStyle; ctx.getImageData(0, 0, 1, 1); ctx.isPointInPath(new Path2D(), 0, 0)`)
	if s := e.W.CanvasState(n); s != s0 {
		t.Errorf("reading the canvas changed its state %d -> %d", s0, s)
	}
	before := e.Renders
	e.Run(`ctx.fillRect(0, 0, 1, 1)`)
	s1 := e.W.CanvasState(n)
	if s1 == s0 {
		t.Errorf("drawing did not change the state")
	}
	if e.Renders == before {
		t.Errorf("drawing did not request a render")
	}
	before = e.Renders
	e.Run(`ctx.fillRect(1, 1, 1, 1)`)
	if e.Renders == before {
		t.Errorf("drawing after CanvasState did not request a render")
	}
	s2 := e.W.CanvasState(n)
	if s2 == s1 {
		t.Errorf("second drawing did not change the state")
	}
	e.Run(`c.setAttribute('height', '20')`)
	if s := e.W.CanvasState(n); s == s2 {
		t.Errorf("resizing did not change the state")
	}
}
