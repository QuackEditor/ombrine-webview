//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"browser/a11y"
	"browser/netload"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

func TestTabAccessibility(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<h1>Heading</h1><a href="#done" onclick="document.title='pressed';return false">Link</a><input aria-label="Field" onfocus="document.title='focused'">`))
	}))
	defer srv.Close()
	watch := newWatcher()
	tab, err := Start(Options{W: 300, H: 200, Scripting: true, Loader: netload.NewLoader(), OnFrame: watch.onFrame, OnState: watch.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	mirror := a11y.NewHub().NewTree()
	tab.SetAccessibility(mirror)
	tab.Navigate(srv.URL)
	var link, field a11y.NodeID
	heading := false
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		heading = false
		mirror.Read(func(v a11y.View) {
			todo := []a11y.NodeID{v.Doc().Root}
			for len(todo) > 0 {
				id := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				n := v.Node(id)
				if n == nil {
					continue
				}
				todo = append(todo, n.Children...)
				switch n.Role {
				case a11y.RoleHeading:
					heading = n.Name == "Heading"
				case a11y.RoleLink:
					if n.Name == "Link" {
						link = n.ID
					}
				case a11y.RoleTextField:
					if n.Name == "Field" {
						field = n.ID
					}
				}
				if n.Bounds.Min.X < 0 || n.Bounds.Min.Y < 0 || n.Bounds.Max.X > 300 || n.Bounds.Max.Y > 200 {
					t.Errorf("unclipped bounds %+v", n.Bounds)
				}
			}
		})
		if heading && link != 0 && field != 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !heading || link == 0 || field == 0 {
		t.Fatalf("page tree missing: nodes=%d doc=%+v", mirror.Len(), mirror.Doc())
	}
	q := mirror.Querier()
	if q == nil {
		t.Fatal("text querier missing")
	}
	var text a11y.NodeID
	mirror.Read(func(v a11y.View) {
		todo := []a11y.NodeID{v.Doc().Root}
		for len(todo) > 0 {
			id := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			n := v.Node(id)
			if n == nil {
				continue
			}
			todo = append(todo, n.Children...)
			if n.Name == "Heading" || n.Role == a11y.RoleHeading {
				text = n.ID
			}
		}
	})
	if text == 0 {
		t.Fatal("heading text node missing")
	}
	rects := q.CharRects(text, 0, 1)
	if len(rects) == 0 || rects[0].Max.X <= rects[0].Min.X {
		// The heading element may not own the text; try its children.
		mirror.Read(func(v a11y.View) {
			n := v.Node(text)
			if n != nil && len(n.Children) > 0 {
				text = n.Children[0]
			}
		})
		rects = q.CharRects(text, 0, 1)
	}
	if len(rects) != 1 || rects[0].Max.X <= rects[0].Min.X || rects[0].Max.Y <= rects[0].Min.Y {
		t.Fatalf("heading char rects: %+v", rects)
	}
	if off := q.OffsetAt(text, (rects[0].Min.X+rects[0].Max.X)/2, (rects[0].Min.Y+rects[0].Max.Y)/2); off < 0 {
		t.Fatalf("heading offset %d", off)
	}
	if !mirror.Do(a11y.Action{Kind: a11y.DoFocus, Node: field}) {
		t.Fatal("focus refused")
	}
	watch.until(t, "accessibility focus", func(s proto.State, _ *image.RGBA) bool { return s.Title == "focused" })
	if !mirror.Do(a11y.Action{Kind: a11y.DoDefault, Node: link}) {
		t.Fatal("default refused")
	}
	watch.until(t, "accessibility default action", func(s proto.State, _ *image.RGBA) bool { return s.Title == "pressed" })
	tab.SetAccessibility(nil)
	if mirror.Len() != 0 || mirror.Do(a11y.Action{Kind: a11y.DoFocus, Node: field}) {
		t.Fatal("detached tree remains active")
	}
	tab.SetAccessibility(mirror)
	deadline = time.Now().Add(10 * time.Second)
	for mirror.Len() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if mirror.Len() == 0 {
		t.Fatalf("reactivation did not reset the tree: %+v", tab.Exit())
	}
}

func TestTabAccessibilityRejectsMalformed(t *testing.T) {
	skipUnavailable(t)
	for _, kind := range []string{"cycle", "oversized", "bad role", "call"} {
		t.Run(kind, func(t *testing.T) {
			tab, err := Start(Options{W: 300, H: 200, Loader: netload.NewLoader()})
			if err != nil {
				t.Fatal(err)
			}
			defer tab.Close()
			tab.SetAccessibility(a11y.NewHub().NewTree())
			a := axFixture()
			switch kind {
			case "cycle":
				a.Update.Nodes[1].Children = []a11y.NodeID{1}
			case "bad role":
				a.Update.Nodes[1].Role = 65535
			}
			b := a.Encode()
			if kind == "oversized" {
				b = make([]byte, proto.MaxAXMessage+1)
			}
			msg := wire.Msg{Payload: b}
			if kind == "call" {
				msg.ID = 1
			}
			tab.accessibility(msg)
			select {
			case <-tab.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("malformed update did not terminate child")
			}
			<-tab.exitDone
			if tab.Exit().Reason != ExitViolation {
				t.Fatalf("exit %+v", tab.Exit())
			}
		})
	}
}
