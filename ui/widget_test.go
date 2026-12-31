package ui

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"browser/dom"
	"browser/engine"
	"browser/netload"
	"browser/platform"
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
	if saved, ok := store.Get(w.ID); !ok || saved.LastOpened == 0 {
		t.Error("app launch missing from Recent")
	}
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

func TestLibraryAddress(t *testing.T) {
	for _, s := range []string{"ombrine://apps", "Ombrine://Apps/", "about:apps"} {
		if resolved := InputToURL(s, ""); resolved != "about:apps" {
			t.Errorf("%s became %s", s, resolved)
		}
	}
}

func TestLibraryEditorActions(t *testing.T) {
	for _, action := range []string{"create", "edit"} {
		t.Run(action, func(t *testing.T) {
			prof := profile.OpenInMemory()
			defer prof.Close()
			s, _ := prof.Widgets()
			d := appDraft{name: "Example", html: "<html><title>Example</title></html>"}
			if err := d.save(s); err != nil {
				t.Fatal(err)
			}
			h := startTabs(t, Config{Profile: prof}, false)
			defer h.stop()
			b := h.b
			h.on(func() { b.navigateInput(b.cur(), "ombrine://apps") })
			h.waitFor("library", func() bool { return !b.cur().loading && b.cur().url == "about:apps" && b.cur().title == "App Library" })
			clickLibraryButton(t, h, action)
			h.waitFor("dedicated AI tab", func() bool { return b.cur().ai != nil })
			h.on(func() {
				draft := b.cur().ai.draft
				if action == "create" && draft != nil {
					t.Error("wrong initial draft")
				}
				if action == "edit" && (draft == nil || draft.id != d.id || draft.html != d.html) {
					t.Error("missing editor source")
				}
			})
		})
	}
}

func TestLibraryPrivateLaunch(t *testing.T) {
	p := profile.OpenPrivate(profile.Prefs{}, nil)
	defer p.Close()
	s, _ := p.Widgets()
	d := appDraft{name: "Example", html: "<html><title>Private game</title></html>"}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	h := startTabs(t, Config{Profile: p, Private: true}, false)
	defer h.stop()
	h.on(func() { h.b.navigateInput(h.b.cur(), d.id.Origin()+"/") })
	h.waitFor("private app", func() bool { return h.b.cur().title == "Private game" })
	if w, ok := s.Get(d.id); !ok || w.LastOpened != 0 {
		t.Fatal("private launch recorded")
	}
}

func TestLibraryPackageLaunch(t *testing.T) {
	for _, mode := range []string{"0", "1"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "1" {
				skipNoTabProcess(t)
			}
			t.Setenv("BROWSER_TAB_PROCESS", mode)
			prof := profile.OpenInMemory()
			defer prof.Close()
			s, _ := prof.Widgets()
			d := appDraft{name: "Example", html: "<html><title>Example</title></html>"}
			if err := d.save(s); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "Été game.OMBRINE")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.WritePackage(d.id, f); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			h := startTabs(t, Config{Profile: prof, Home: path}, false)
			defer h.stop()
			b := h.b
			check := func(count int) {
				t.Helper()
				h.waitFor("review", func() bool {
					return len(b.tabs) == count && !b.cur().loading && b.cur().url == "about:apps" && b.cur().title == "App Library"
				})
				var page *engine.Page
				h.on(func() { page = enginePage(b.cur().page) })
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				install := false
				page.Do(ctx, func(doc *engine.Doc) {
					doc.Document().Walk(func(n *dom.Node) bool {
						if n.IsHTMLElement("button") && n.GetAttr("value") == "install" {
							install = true
						}
						return true
					})
				})
				if !install || len(s.List()) != 1 {
					t.Fatalf("launch %d: install button %v, apps %d", count, install, len(s.List()))
				}
			}
			check(1)
			h.on(func() { b.openHandedOff(netload.FilePathToURL(path)) })
			check(2)
			h.on(func() { b.handleOpenURL(platform.OpenURLEvent{Kind: platform.OpenPackage, Text: path}) })
			check(3)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := widgets.ReadPackage(raw)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := s.InstallPackage(pkg)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Apply(d.id, widgets.Change{Write: map[string][]byte{"index.html": []byte("<title>Updated</title>")}}); err != nil {
				t.Fatal(err)
			}
			f, err = os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.WritePackage(d.id, f); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			h.on(func() { b.openHandedOff(netload.FilePathToURL(path)) })
			h.waitFor("update review", func() bool { return len(b.tabs) == 4 && !b.cur().loading && b.cur().title == "App Library" })
			clickLibraryButton(t, h, "update-package")
			h.waitFor("app updated", func() bool { r, ok := s.InstalledRelease(installed.ID); return ok && r.Release == 2 })
			if len(s.List()) != 2 {
				t.Fatal("extra copy installed")
			}
		})
	}
	for _, raw := range []string{"https://example.org/a.ombrine", "file://host/a.ombrine", "file:////host/a.ombrine", "file:///tmp/a.ombrine?x", "/tmp/demo.zip"} {
		if packageLaunchPath(raw) != "" {
			t.Error(raw)
		}
	}
}

func clickLibraryButton(t *testing.T, h *tabsHarness, action string) {
	t.Helper()
	b := h.b
	var page *engine.Page
	var chrome int
	h.on(func() { page = b.cur().page.(*engine.Page); chrome = b.ch })
	// The internal action channel requires a visible page for 500 ms.
	time.Sleep(600 * time.Millisecond)
	h.shot("library-" + action + ".png")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var x, y int
	page.Do(ctx, func(doc *engine.Doc) {
		doc.Document().Walk(func(n *dom.Node) bool {
			if n.IsHTMLElement("button") && n.GetAttr("value") == action {
				if box, ok := doc.Layout().BorderBox(n); ok {
					x = int(box.Min.X + box.W()/2)
					y = chrome + int(box.Min.Y+box.H()/2)
				}
			}
			return true
		})
	})
	if x == 0 || y == 0 {
		t.Fatal("missing library button", action)
	}
	t.Log("library button", action, x, y)
	h.win.Inject(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseMove})
	h.win.Inject(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseDown, Button: platform.ButtonLeft, Buttons: 1})
	h.win.Inject(platform.MouseEvent{X: x, Y: y, Kind: platform.MouseUp, Button: platform.ButtonLeft})
}
