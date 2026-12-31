package engine

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"browser/profile"
	"browser/profile/widgets"
)

func TestWidgetsPage(t *testing.T) {
	t.Parallel()
	prof := profile.OpenInMemory()
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
	page := func(q url.Values, action bool) string { return tp.Page.widgetsPage(q, &ipCtx{Action: action}) }

	html := page(url.Values{}, false)
	if !strings.Contains(html, "You have no apps") || strings.Contains(html, `value="create"`) {
		t.Fatal("empty page")
	}
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	html = page(nil, false)
	l := s.List()
	if len(l) != 1 || l[0].Name != "Example" {
		t.Fatalf("create: %+v", l)
	}
	id := string(l[0].ID)
	if !strings.Contains(html, `href="app://`+id+`/"`) || !strings.Contains(html, "Offline") {
		t.Fatal("row: no open link or badge")
	}
	// rename, with markup escaped
	html = page(url.Values{"do": {"rename"}, "id": {id}, "name": {"<b>My</b> clock"}}, true)
	if w, _ := s.Get(l[0].ID); w.Name != "<b>My</b> clock" || strings.Contains(html, "<b>My</b>") {
		t.Fatal("rename or escaping")
	}
	// Rename does not create a file revision. Even a stale Undo form
	// must leave the installation intact.
	undo := url.Values{"do": {"undo"}, "id": {id}}
	original, err := s.ReadFile(l[0].ID, "index.html")
	if err != nil || strings.Contains(html, `value="undo"`) {
		t.Fatal("unexpected initial state", err)
	}
	page(undo, true)
	if _, err := s.Apply(l[0].ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("changed")}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page(nil, false), `value="undo"`) {
		t.Fatal("missing undo")
	}
	page(undo, false)
	if !s.CanUndo(l[0].ID) {
		t.Fatal("undo without a verified action")
	}
	html = page(undo, true)
	if restored, err := s.ReadFile(l[0].ID, "index.html"); err != nil || string(restored) != string(original) || strings.Contains(html, `value="undo"`) {
		t.Fatal("undo did not restore installation", err)
	}
	// delete asks first
	html = page(url.Values{"do": {"delete-ask"}, "id": {id}}, true)
	if len(s.List()) != 1 || !strings.Contains(html, "cannot be undone") {
		t.Fatal("delete did not ask")
	}
	page(url.Values{"do": {"delete"}, "id": {id}}, true)
	if len(s.List()) != 0 {
		t.Fatal("delete")
	}
	if html = page(url.Values{"do": {"delete"}, "id": {id}}, true); !strings.Contains(html, "no longer exists") {
		t.Fatal("deleting a missing widget")
	}
}

// The new-tab page links to about:apps and shows the user's widgets
// with the browser's badge; visiting a widget is not recorded in history.
func TestNewTabWidgets(t *testing.T) {
	t.Parallel()
	prof := profile.OpenInMemory()
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
	u, _ := url.Parse("about:newtab")
	html, _ := tp.Page.newTabPage(u)
	if !strings.Contains(html, `href="about:apps"`) || strings.Contains(html, "app://") {
		t.Fatal("new tab without widgets")
	}
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	w := s.List()[0]
	html, _ = tp.Page.newTabPage(u)
	if !strings.Contains(html, `href="`+w.ID.Origin()+`/"`) || !strings.Contains(html, "Example") || !strings.Contains(html, "Offline") {
		t.Fatal("widget tile missing")
	}
	tp.load(w.ID.Origin() + "/")
	if top := prof.History().TopSites(10); len(top) != 0 {
		t.Fatalf("widget visit in history: %+v", top)
	}
}

// Clear browsing data keeps widget data unless "Data of widgets and
// games" is ticked.
func TestClearBrowsingDataWidgets(t *testing.T) {
	prof := profile.OpenInMemory()
	s, _ := prof.Widgets()
	w, _ := s.Create("W", "offline", nil, "made")
	o := w.ID.Origin()
	prof.LocalStorage(o).Set("save", "1")
	all := map[string]bool{"history": true, "downloads": true, "cookies": true, "cache": true, "hsts": true}
	clearBrowsingData(prof, nil, all, time.Time{})
	if v, _ := prof.LocalStorage(o).Get("save"); v != "1" {
		t.Fatal("cleared widget data without the box")
	}
	clearBrowsingData(prof, nil, map[string]bool{"widgets": true}, time.Time{})
	if _, ok := prof.LocalStorage(o).Get("save"); ok {
		t.Fatal("widget data kept")
	}
	if len(s.List()) != 1 {
		t.Fatal("widget removed")
	}
}

func installTestWidget(t *testing.T, s *widgets.Store) {
	t.Helper()
	w, err := s.Create("Example", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{
		"index.html":  []byte("<title>Example</title>"),
		"widget.json": []byte(`{"start":"index.html","sizes":["small","tab"]}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWidgetVersionHistory(t *testing.T) {
	t.Parallel()
	prof := profile.OpenInMemory()
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
	page := func(q url.Values, action bool) string { return tp.Page.widgetsPage(q, &ipCtx{Action: action}) }
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	read := func() string {
		b, err := s.ReadFile(id, "index.html")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	first := read()
	if _, err := s.Apply(id, widgets.Change{Write: map[string][]byte{"index.html": []byte("second")}}); err != nil {
		t.Fatal(err)
	}
	html := page(url.Values{"do": {"versions"}, "id": {string(id)}}, true)
	for _, want := range []string{"Version history for Example", "Version 1", "Version 2", `name="current" value="2"`, `value="restore"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	q := url.Values{"do": {"restore"}, "id": {string(id)}, "current": {"2"}, "version": {"1"}}
	page(q, false)
	if read() != "second" {
		t.Fatal("unverified restore")
	}
	if !strings.Contains(page(q, true), "Restored version 1") || read() != first {
		t.Fatal("restore failed")
	}
	if !strings.Contains(page(q, true), "Could not restore") {
		t.Fatal("accepted stale form")
	}
	if h, err := s.History(id); err != nil || len(h) != 3 || h[0].Rev != 3 {
		t.Fatal(h, err)
	}
	if _, err := s.Undo(id); err != nil || read() != "second" {
		t.Fatal("undo restore", err)
	}
}
