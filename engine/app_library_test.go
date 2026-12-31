package engine

import (
	"archive/zip"
	"net/url"
	"os"
	"strings"
	"testing"

	"browser/internal/widgetid"
	"browser/profile"
)

func TestAppLibrary(t *testing.T) {
	dir := t.TempDir()
	prof := profile.OpenInMemoryWithPrefs(profile.Prefs{DownloadDir: dir}, nil)
	t.Cleanup(func() { prof.Close() })
	store, _ := prof.Widgets()
	installTestWidget(t, store)
	id := store.List()[0].ID
	if err := prof.LocalStorage(id.Origin()).Set("secret", "user score"); err != nil {
		t.Fatal(err)
	}
	opened := make(chan widgetid.ID, 3)
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof; c.OpenAppEditor = func(id widgetid.ID) { opened <- id } })
	tp.load("about:apps?do=edit&id=" + string(id))
	if len(opened) != 0 {
		t.Fatal("navigation triggered edit")
	}
	act := func(action string) { ipAct(tp, formWith("do", action), nil, "do="+action) }
	act("create")
	act("edit")
	if len(opened) != 2 || <-opened != "" || <-opened != id {
		t.Fatal("wrong editor target")
	}
	act("favorite")
	if w, _ := store.Get(id); !w.Favorite {
		t.Fatal("favorite not persisted")
	}
	act("duplicate")
	list := store.List()
	if len(list) != 2 || list[1].Name != "Copy of Example" || list[1].Favorite {
		t.Fatal(list)
	}
	if v, _ := prof.LocalStorage(list[1].ID.Origin()).Get("secret"); v != "" {
		t.Fatal("copied user data")
	}
	tp.load("about:apps?view=favorites")
	if strings.Contains(docText(tp), "Copy of Example") || !hasElement(tp, named("button", "do", "unfavorite")) {
		t.Fatal("favorites", docText(tp))
	}
	act("export")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(err, files)
	}
	archive, err := zip.OpenReader(dir + string(os.PathSeparator) + files[0].Name())
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 2 {
		t.Fatal("unexpected archive contents")
	}
	for _, f := range archive.File {
		if f.Name != "index.html" && f.Name != "widget.json" {
			t.Fatal(f.Name)
		}
	}
	if err = store.MarkOpened(id); err != nil {
		t.Fatal(err)
	}
	tp.load("about:apps?view=recent")
	if !strings.Contains(docText(tp), "Example") || strings.Contains(docText(tp), "Copy of Example") {
		t.Fatal(docText(tp))
	}
	tp.load("about:apps?q=cOpY")
	if hasElement(tp, named("button", "do", "unfavorite")) || !strings.Contains(docText(tp), "Copy of Example") {
		t.Fatal(docText(tp))
	}
}

func TestAppLibraryPrivate(t *testing.T) {
	p := profile.OpenPrivate(profile.Prefs{}, nil)
	defer p.Close()
	s, _ := p.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	tp := newTestPage(t, false, func(c *Config) { c.Profile = p; c.OpenAppEditor = func(widgetid.ID) { t.Error("private edit") } })
	for _, action := range []string{"create", "edit", "favorite", "duplicate", "delete"} {
		html := tp.Page.widgetsPage(url.Values{"do": {action}, "id": {string(id)}}, &ipCtx{Action: true})
		if strings.Contains(html, `value="create"`) || strings.Contains(html, `value="favorite"`) {
			t.Fatal("private write actions")
		}
	}
	if list := s.List(); len(list) != 1 || list[0].Favorite {
		t.Fatal(list)
	}
}
