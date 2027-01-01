package engine

import (
	"context"
	"image"
	"net/url"
	"strings"
	"testing"
	"time"

	"browser/internal/widgetid"
	"browser/platform"
	"browser/profile"
	"browser/profile/widgets"
)

func TestWidgetTile(t *testing.T) {
	prof := profile.OpenInMemory()
	t.Cleanup(func() { prof.Close() })
	events := make(chan platform.Event, 16)
	stopped := make(chan struct{}, 2)
	tp := newTestPage(t, false, func(c *Config) {
		c.Profile = prof
		c.RunWidgetTile = func(ctx context.Context, id widgetid.ID, w, h int, in <-chan platform.Event, frame func(*image.RGBA)) {
			defer func() { stopped <- struct{}{} }()
			frame(image.NewRGBA(image.Rect(0, 0, w, h)))
			for {
				select {
				case <-ctx.Done():
					return
				case e := <-in:
					events <- e
				}
			}
		}
	})
	page := func(v url.Values) string { return tp.Page.widgetsPage(v, &ipCtx{Action: true}) }
	store, _ := prof.Widgets()
	installTestWidget(t, store)
	id := string(store.List()[0].ID)
	if html := page(url.Values{"do": {"tile"}, "id": {id}, "size": {"small"}}); !strings.Contains(html, `value="small" selected`) {
		t.Fatal("tile selection failed")
	}
	tp.load("about:newtab")
	nodes := ntpElems(tp, "canvas")
	if len(nodes) != 1 {
		t.Fatalf("want one live tile, got %d", len(nodes))
	}
	n := nodes[0]
	var x, y int
	tp.waitFor("first live frame", func(d *Doc) bool {
		b, ok := d.Layout().BorderBox(n)
		if !ok || d.ds.widgetTiles[n] == nil || d.ds.widgetTiles[n].img == nil {
			return false
		}
		x, y = int(b.Min.X)+35, int(b.Min.Y)+30
		return true
	})
	tp.SendInput(platform.KeyEvent{Down: true, Key: "a"})
	tp.idle()
	if len(events) > 0 {
		t.Fatal("page input reached tile")
	}
	tp.clickAt(x, y)
	tp.SendInput(platform.KeyEvent{Down: true, Key: "b"})
	tp.idle()
	for _, want := range []string{"down", "up", "b"} {
		select {
		case ev := <-events:
			switch e := ev.(type) {
			case platform.MouseEvent:
				if e.X < 34 || e.X > 35 || e.Y < 29 || e.Y > 30 || (e.Kind == platform.MouseDown) != (want == "down") {
					t.Fatalf("unexpected tile pointer %+v, want %s", e, want)
				}
			case platform.KeyEvent:
				if e.Key != want {
					t.Fatalf("key %q want %q", e.Key, want)
				}
			default:
				t.Fatalf("unexpected input %T", e)
			}
		case <-time.After(time.Second):
			t.Fatal("no tile input", want)
		}
	}
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseDown, Button: platform.ButtonLeft, X: x, Y: y})
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseUp, Button: platform.ButtonLeft, X: 2, Y: 3})
	for _, kind := range []platform.MouseKind{platform.MouseDown, platform.MouseUp} {
		select {
		case ev := <-events:
			e, ok := ev.(platform.MouseEvent)
			if !ok || e.Kind != kind || (kind == platform.MouseUp && (e.X != -1 || e.Y != -1)) {
				t.Fatalf("unexpected drag event %+v", ev)
			}
		case <-time.After(time.Second):
			t.Fatal("missing tile drag event", kind)
		}
	}
	// Leaving the window mid-press releases the tile and its keyboard focus.
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseDown, Button: platform.ButtonLeft, X: x, Y: y})
	tp.SendInput(platform.FocusEvent{Focused: false})
	tp.SendInput(platform.FocusEvent{Focused: true})
	tp.SendInput(platform.KeyEvent{Down: true, Key: "c"})
	tp.idle()
	for _, kind := range []platform.MouseKind{platform.MouseDown, platform.MouseUp} {
		select {
		case ev := <-events:
			e, ok := ev.(platform.MouseEvent)
			if !ok || e.Kind != kind || (kind == platform.MouseUp && (e.X != -1 || e.Y != -1)) {
				t.Fatalf("unexpected event around a window blur %+v, want %v", ev, kind)
			}
		case <-time.After(time.Second):
			t.Fatal("window blur did not release the tile", kind)
		}
	}
	select {
	case ev := <-events:
		t.Fatalf("tile kept keyboard focus after a window blur: %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
	tp.SetVisible(false)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("hidden tile still running")
	}
}

func TestWidgetRevisionReload(t *testing.T) {
	p := profile.OpenInMemory()
	t.Cleanup(func() { p.Close() })
	s, _ := p.Widgets()
	w, _ := s.Create("changing", widgets.Offline, nil, widgets.Made)
	write := func(title string) {
		if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"widget.json": []byte(`{"start":"home.html"}`), "home.html": []byte("<title>" + title + "</title>")}}); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	tp := newWebPage(t, withProfile(p))
	tp.load(w.ID.Origin() + "/")
	title := func(want string) { tp.waitFor(want, func(d *Doc) bool { return d.Document().Title() == want }) }
	title("first")
	write("second")
	title("second")
	if _, err := s.Undo(w.ID); err != nil {
		t.Fatal(err)
	}
	title("first")
	if err := p.DeleteWidget(w.ID); err != nil {
		t.Fatal(err)
	}
	title("App Library")
}
