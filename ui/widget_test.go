package ui

import (
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"browser/profile"
	"browser/profile/widgets"
)

func TestRemoteWidgetHandoff(t *testing.T) {
	skipNoTabProcess(t)
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	h := newKbdHarness(t, "about:apps")
	h.waitFor("apps page", func(b *Browser) bool { return b.cur().url == "about:apps" })
	store, err := h.b.prof.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.Create("Example Clock", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	change := func(title string) {
		if _, err := store.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("<title>" + title + "</title>")}}); err != nil {
			t.Fatal(err)
		}
	}
	change("initial")
	h.onUI(func(b *Browser) {
		for _, it := range b.buildSuggestions("example clock") {
			if it.kind == sApp && it.url == w.ID.Origin()+"/" {
				b.acceptSuggestion(it, false)
				return
			}
		}
		t.Error("no app suggestion")
	})
	var first *remotePage
	h.waitFor("app in its own tab process", func(b *Browser) bool {
		first, _ = b.cur().page.(*remotePage)
		return first != nil && first.widget == w.ID && b.cur().title == "initial" && strings.HasPrefix(tabTitle(b.cur()), "Offline")
	})
	change("updated")
	h.waitFor("new app revision", func(b *Browser) bool { return b.cur().page != first && b.cur().title == "updated" })
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "data:text/html,<title>outside</title>") })
	h.waitFor("regular process", func(b *Browser) bool {
		p, ok := b.cur().page.(*remotePage)
		return ok && p.widget == "" && b.cur().title == "outside" && b.cur().widgetBadge == ""
	})
}

func TestWidgetTileProcess(t *testing.T) {
	skipNoTabProcess(t)
	p := profile.OpenInMemory()
	defer p.Close()
	store, err := p.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.Create("Green", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	paint := func(color string) {
		_, err := store.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("<style>html{background:" + color + "}</style><body>tile")}})
		if err != nil {
			t.Fatal(err)
		}
	}
	paint("#00ff00")
	run := widgetTileRunner(p, p.NewLoader())
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	green, changed, done := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	go func() {
		defer close(done)
		run(ctx, w.ID, 280, 240, nil, func(img *image.RGBA) {
			if img == nil {
				changed <- struct{}{}
				return
			}
			if c := img.RGBAAt(100, 100); c.G > 200 && c.R < 40 {
				select {
				case green <- struct{}{}:
				default:
				}
			}
		})
	}()
	select {
	case <-green:
	case <-done:
		t.Fatal("tile stopped before painting")
	case <-ctx.Done():
		t.Fatal("tile never painted")
	}
	paint("#0000ff")
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("old tile stayed active")
	}
	select {
	case <-changed:
	default:
		t.Fatal("missing invalidation")
	}
}
